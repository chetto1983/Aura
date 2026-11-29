package openai_compat

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/llm"
)

// heldBody serves events, then holds the body open until the request's context is done.
type heldBody struct {
	events io.Reader
	done   <-chan struct{}
}

func (b *heldBody) Read(p []byte) (int, error) {
	n, err := b.events.Read(p)
	if errors.Is(err, io.EOF) {
		<-b.done
	}
	return n, err
}

func (*heldBody) Close() error { return nil }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A reader that has not kept up leaves the buffer full when its context ends: the stream
// still closes on the context's error, never cleanly, since the agent takes a clean close
// with text and no finish reason as a complete answer.
func TestAFullBufferStillEndsOnTheContextsError(t *testing.T) {
	var events bytes.Buffer
	for range 40 {
		events.WriteString("data: {\"id\":\"gen-1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"x\"},\"finish_reason\":null}]}\n\n")
	}
	client := New(testConfig("https://openrouter.invalid/api/v1"))
	client.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       &heldBody{events: bytes.NewReader(events.Bytes()), done: r.Context().Done()},
			Request:    r,
		}, nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream, err := client.Stream(ctx, llm.Request{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	for len(stream) < cap(stream) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	var chunks []llm.Chunk
	for chunk := range stream {
		if chunk.FinishReason != "" || chunk.ToolCall != nil {
			t.Fatalf("a stream the context ended still finished: %#v", chunk)
		}
		chunks = append(chunks, chunk)
	}
	if len(chunks) == 0 || !errors.Is(chunks[len(chunks)-1].Err, context.Canceled) {
		t.Fatalf("stream closed after %d chunks without context.Canceled", len(chunks))
	}
}
