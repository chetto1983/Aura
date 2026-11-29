package anthropic

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/llm"
)

// streamUntilCanceled sends one request whose context the test controls: cancel is called
// once handler has signalled arrived, and the stream is then drained. It returns what the
// client logged.
func streamUntilCanceled(t *testing.T, ctx context.Context, cancel context.CancelFunc, handler func(w http.ResponseWriter, r *http.Request, arrived chan<- struct{})) string {
	t.Helper()
	arrived := make(chan struct{}, 1)
	client := fixtureClient(t, testConfig(), func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		handler(w, r, arrived)
	})
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	client.logger = func() *slog.Logger { return logger }
	go func() {
		<-arrived
		if cancel != nil {
			cancel()
		}
	}()
	stream, err := client.Stream(ctx, userRequest("hi"))
	if err == nil {
		drainStream(stream)
	} else if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Stream: %v", err)
	}
	return buf.String()
}

func blockBeforeAnyByte(_ http.ResponseWriter, r *http.Request, arrived chan<- struct{}) {
	arrived <- struct{}{}
	<-r.Context().Done()
}

func blockAfterADelta(w http.ResponseWriter, r *http.Request, arrived chan<- struct{}) {
	writeEvents(w, reply(textBlock(0, "partial"))...)
	arrived <- struct{}{}
	<-r.Context().Done()
}

// A cancel is the caller stopping the turn, not a failed request, and the other routes log
// no per-request line at all: whenever it lands, before the stream opens or mid-stream, it
// leaves no line.
func TestACanceledRequestLeavesNoLine(t *testing.T) {
	for name, handler := range map[string]func(http.ResponseWriter, *http.Request, chan<- struct{}){
		"before any byte": blockBeforeAnyByte,
		"mid-stream":      blockAfterADelta,
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if line := streamUntilCanceled(t, ctx, cancel, handler); line != "" {
				t.Fatalf("a canceled request logged %q", line)
			}
		})
	}
}

// A deadline is a timeout, not the caller stopping: it still leaves its failure line.
func TestADeadlineStillLeavesAFailureLine(t *testing.T) {
	for name, handler := range map[string]func(http.ResponseWriter, *http.Request, chan<- struct{}){
		"before any byte": blockBeforeAnyByte,
		"mid-stream":      blockAfterADelta,
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			line := streamUntilCanceled(t, ctx, nil, handler)
			if !bytes.Contains([]byte(line), []byte(`level=WARN msg="anthropic request failed"`)) || !bytes.Contains([]byte(line), []byte("error_class=timeout")) {
				t.Fatalf("a request past its deadline logged %q, want one timeout failure line", line)
			}
		})
	}
}

// cleanEndBody serves the recorded events, then holds the body open until the request's
// context is done and ends it with a clean io.EOF. Over a real TLS connection that end is a
// race the deadline test above lost 4 runs in 200 (2026-11-29): the transport's close
// sends close_notify first, and the server can finish its chunked body before the socket
// closes. Here it is every run.
type cleanEndBody struct {
	events io.Reader
	done   <-chan struct{}
}

func (b *cleanEndBody) Read(p []byte) (int, error) {
	n, err := b.events.Read(p)
	if errors.Is(err, io.EOF) {
		<-b.done
	}
	return n, err
}

func (*cleanEndBody) Close() error { return nil }

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func cleanEndClient(events ...sseEvent) (*Client, *bytes.Buffer) {
	recorded := httptest.NewRecorder()
	writeEvents(recorded, events...)
	hc := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     recorded.Header().Clone(),
			Body:       &cleanEndBody{events: bytes.NewReader(recorded.Body.Bytes()), done: r.Context().Done()},
			Request:    r,
		}, nil
	})}
	var buf bytes.Buffer
	client := newClient(testConfig(), staticKey(houseKey), hc, "https://claude.invalid")
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	client.logger = func() *slog.Logger { return logger }
	return client, &buf
}

// A stream the context ended is the context's failure however the body reports its end:
// the deadline is a timeout, the cancel leaves no line, and neither is a cut stream.
func TestAContextThatEndsTheBodyCleanlyNamesItself(t *testing.T) {
	for name, tc := range map[string]struct {
		stop     func(context.Context) (context.Context, context.CancelFunc)
		want     error
		wantLine string
	}{
		"deadline": {func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithTimeout(ctx, 50*time.Millisecond)
		}, context.DeadlineExceeded, "error_class=timeout"},
		"cancel": {func(ctx context.Context) (context.Context, context.CancelFunc) {
			ctx, cancel := context.WithCancel(ctx)
			time.AfterFunc(50*time.Millisecond, cancel)
			return ctx, cancel
		}, context.Canceled, ""},
	} {
		t.Run(name, func(t *testing.T) {
			client, logged := cleanEndClient(reply(textBlock(0, "partial"))...)
			ctx, cancel := tc.stop(t.Context())
			defer cancel()
			stream, err := client.Stream(ctx, userRequest("hi"))
			if err != nil {
				t.Fatal(err)
			}
			wantContextEnd(t, drainStream(stream), tc.want)
			line := logged.String()
			if tc.wantLine == "" {
				if line != "" {
					t.Fatalf("logged %q, want no line", line)
				}
				return
			}
			if !strings.Contains(line, `level=WARN msg="anthropic request failed"`) || !strings.Contains(line, tc.wantLine) {
				t.Fatalf("logged %q, want one failure line with %s", line, tc.wantLine)
			}
		})
	}
}

// wantContextEnd holds the stream's contract when the context ends it: the channel closes
// only after an error, and that error is the context's. The agent takes a clean close with
// text and no finish reason as a complete answer.
func wantContextEnd(t *testing.T, chunks []llm.Chunk, want error) {
	t.Helper()
	for _, chunk := range chunks {
		if chunk.FinishReason != "" || chunk.ToolCall != nil {
			t.Fatalf("a stream the context ended still finished: %#v", chunk)
		}
	}
	if len(chunks) == 0 || !errors.Is(chunks[len(chunks)-1].Err, want) {
		t.Fatalf("stream closed after %d chunks without %v: %#v", len(chunks), want, chunks)
	}
}

// A reader that has not kept up leaves the buffer full when its context ends: the stream
// still closes on the context's error, without waiting for the reader to make room.
func TestAFullBufferStillEndsOnTheContextsError(t *testing.T) {
	events := []sseEvent{messageStart(10, 0, 0, "[]"), blockStart(0, `{"type":"text","text":""}`)}
	for range 40 {
		events = append(events, delta(0, "text_delta", "text", "x"))
	}
	client, _ := cleanEndClient(events...)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stream, err := client.Stream(ctx, userRequest("hi"))
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); len(stream) < cap(stream); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("the buffer holds %d of %d chunks after 5s", len(stream), cap(stream))
		}
	}
	cancel()
	wantContextEnd(t, drainStream(stream), context.Canceled)
}
