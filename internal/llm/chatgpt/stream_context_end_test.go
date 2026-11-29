package chatgpt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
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

// heldClient answers GET /v1/models with the vision catalogue and every response stream with
// deltas copies of a text delta held open by a heldBody.
func heldClient(deltas int) *Client {
	var events bytes.Buffer
	for range deltas {
		fmt.Fprintf(&events, "event: response.output_text.delta\ndata: %s\n\n", `{"type":"response.output_text.delta","delta":"x"}`)
	}
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(visionCatalog)), Request: r}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"text/event-stream"}},
			Body:       &heldBody{events: bytes.NewReader(events.Bytes()), done: r.Context().Done()},
			Request:    r,
		}, nil
	})}
	client := newClient(llm.Config{ShowReasoning: true}, tokenSource{token: "oauth-test-token"}, hc, "https://chatgpt.invalid/v1")
	client.cfg.Model = "vision"
	return client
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

// contextEnds stops a context the two ways a caller does: a deadline, and a cancel.
var contextEnds = map[string]struct {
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
}

// A reader that has not kept up leaves the buffer full when its context ends: the stream
// still closes on the context's error, never cleanly, since the agent takes a clean close
// with text and no finish reason as a complete answer.
func TestAFullBufferStillEndsOnTheContextsError(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream, err := heldClient(40).Stream(ctx, llm.Request{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); len(stream) < cap(stream); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the buffer holds %d of %d chunks after 5s", len(stream), cap(stream))
		}
	}
	cancel()
	wantContextEnd(t, stream, context.Canceled)
}

// A stream the context ended is the context's failure however the body reports its end: a
// clean EOF on a deadline is a timeout, not ErrStreamIncomplete.
func TestAContextThatEndsTheBodyCleanlyNamesItself(t *testing.T) {
	for name, end := range contextEnds {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := end.stop(t.Context())
			defer cancel()
			stream, err := heldClient(1).Stream(ctx, llm.Request{Model: "m"})
			if err != nil {
				t.Fatal(err)
			}
			wantContextEnd(t, stream, end.want)
		})
	}
}

// Describe reads the same stream end: an image read the context ended fails with the
// context's error, so a deadline is a timeout to retry and not a refusal.
func TestADescribeTheContextEndsNamesTheContext(t *testing.T) {
	for name, end := range contextEnds {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := end.stop(t.Context())
			defer cancel()
			text, err := heldClient(1).Describe(ctx, []byte("png-bytes"), "image/png", "Read this.")
			if !errors.Is(err, end.want) || text != "" {
				t.Fatalf("Describe = %q, %v; want %v", text, err, end.want)
			}
		})
	}
}
