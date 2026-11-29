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

// heldBody serves events, then holds the body open until the request's context is done and
// ends it with a clean io.EOF: over TLS a transport's close can let the server finish its
// chunked body first (measured on anthropic, 7 runs in 1800). Here it is every run.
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

// heldStream opens a stream of deltas text chunks, held open by a heldBody.
func heldStream(t *testing.T, ctx context.Context, deltas int) <-chan llm.Chunk {
	t.Helper()
	var events bytes.Buffer
	for range deltas {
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
	stream, err := client.Stream(ctx, llm.Request{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	return stream
}

// wantContextEnd holds the stream's contract when the context ends it: the channel closes
// only after the context's error, and nothing before it finished the answer.
func wantContextEnd(t *testing.T, stream <-chan llm.Chunk, want error) {
	t.Helper()
	var chunks []llm.Chunk
	for chunk := range stream {
		if chunk.FinishReason != "" || chunk.ToolCall != nil {
			t.Fatalf("a stream the context ended still finished: %#v", chunk)
		}
		chunks = append(chunks, chunk)
	}
	if len(chunks) == 0 || !errors.Is(chunks[len(chunks)-1].Err, want) {
		t.Fatalf("stream closed after %d chunks without %v: %#v", len(chunks), want, chunks)
	}
}

// A reader that has not kept up leaves the buffer full when its context ends: the stream
// still closes on the context's error, never cleanly, since the agent takes a clean close
// with text and no finish reason as a complete answer.
func TestAFullBufferStillEndsOnTheContextsError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream := heldStream(t, ctx, 40)
	for deadline := time.Now().Add(5 * time.Second); len(stream) < cap(stream); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the buffer holds %d of %d chunks after 5s", len(stream), cap(stream))
		}
	}
	cancel()
	wantContextEnd(t, stream, context.Canceled)
}

// A stream the context ended is the context's failure however the body reports its end: a
// clean EOF on a deadline is a timeout, not errStreamMissingFinishReason.
func TestAContextThatEndsTheBodyCleanlyNamesItself(t *testing.T) {
	for name, tc := range map[string]struct {
		stop func(context.Context) (context.Context, context.CancelFunc)
		want error
	}{
		"deadline": {func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithTimeout(ctx, 50*time.Millisecond)
		}, context.DeadlineExceeded},
		"cancel": {func(ctx context.Context) (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(ctx)
			time.AfterFunc(50*time.Millisecond, cancel)
			return ctx, cancel
		}, context.Canceled},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := tc.stop(t.Context())
			defer cancel()
			wantContextEnd(t, heldStream(t, ctx, 1), tc.want)
		})
	}
}
