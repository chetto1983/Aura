package llm

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.uber.org/goleak"
)

func drainPipe(stream <-chan Chunk) []Chunk {
	var chunks []Chunk
	for chunk := range stream {
		chunks = append(chunks, chunk)
	}
	return chunks
}

// A produce that returns nil after its finish reason closes the stream cleanly.
func TestPipeClosesCleanlyAfterTheFinishReason(t *testing.T) {
	stream := Pipe(t.Context(), func(emit func(Chunk) error) error {
		if err := emit(Chunk{Text: "hi"}); err != nil {
			return err
		}
		return emit(Chunk{FinishReason: "stop"})
	})
	chunks := drainPipe(stream)
	if len(chunks) != 2 || chunks[0].Text != "hi" || chunks[1].FinishReason != "stop" {
		t.Fatalf("chunks = %#v, want the text then the finish reason", chunks)
	}
}

// A reader that keeps reading gets every chunk and then the error, with nothing dropped.
func TestPipeEndsOnTheErrorAfterEveryChunk(t *testing.T) {
	failure := errors.New("provider failed")
	stream := Pipe(t.Context(), func(emit func(Chunk) error) error {
		for range 3 * streamBuffer {
			if err := emit(Chunk{Text: "x"}); err != nil {
				return err
			}
		}
		return failure
	})
	chunks := drainPipe(stream)
	if len(chunks) != 3*streamBuffer+1 || !errors.Is(chunks[len(chunks)-1].Err, failure) {
		t.Fatalf("got %d chunks ending on %v, want %d ending on the failure", len(chunks), chunks[len(chunks)-1].Err, 3*streamBuffer+1)
	}
}

// A reader that stopped reading leaves the buffer full when the context ends: the goroutine
// still exits without waiting for room, and the error replaces the oldest unread chunk.
func TestPipeNeverWaitsOnAReaderThatStopped(t *testing.T) {
	before := goleak.IgnoreCurrent()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream := Pipe(ctx, func(emit func(Chunk) error) error {
		for {
			if err := emit(Chunk{Text: "x"}); err != nil {
				return err
			}
		}
	})
	for deadline := time.Now().Add(5 * time.Second); len(stream) < cap(stream); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the buffer holds %d of %d chunks after 5s", len(stream), cap(stream))
		}
	}
	cancel()
	goleak.VerifyNone(t, before)
	chunks := drainPipe(stream)
	if len(chunks) != streamBuffer || !errors.Is(chunks[len(chunks)-1].Err, context.Canceled) {
		t.Fatalf("got %d chunks ending on %v, want %d ending on context.Canceled", len(chunks), chunks[len(chunks)-1].Err, streamBuffer)
	}
}
