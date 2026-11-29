package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/ssestream"
	"github.com/chetto1983/aura/internal/llm"
)

// An empty text or thinking delta forwards no chunk: the caller never sees an empty one.
func TestEmptyDeltasForwardNothing(t *testing.T) {
	for name, block := range map[string][]sseEvent{
		"text": {blockStart(0, `{"type":"text","text":""}`), delta(0, "text_delta", "text", ""), delta(0, "text_delta", "text", "Hi"), blockStop(0)},
		"thinking": {
			blockStart(0, `{"type":"thinking","thinking":"","signature":""}`), delta(0, "thinking_delta", "thinking", ""),
			delta(0, "signature_delta", "signature", "sig-1"), blockStop(0),
			blockStart(1, `{"type":"text","text":""}`), delta(1, "text_delta", "text", "Hi"), blockStop(1),
		},
	} {
		t.Run(name, func(t *testing.T) {
			chunks := streamOf(t, testConfig(), append(reply(block), messageDelta("end_turn", 2), messageStop()))
			if len(chunks) != 3 || chunks[0].Text != "Hi" || chunks[0].Reasoning != "" || chunks[1].FinishReason != "stop" || chunks[2].Usage == nil {
				t.Fatalf("chunks %#v", chunks)
			}
		})
	}
}

// A tool input that is not JSON still replays: the SDK writes the block back with an empty
// object, so the provider state always encodes, and the call carries "{}" like a tool with
// no input. This is why finish's encode error has no stream that reaches it.
func TestUnparsableToolInputStillReplays(t *testing.T) {
	events := append(reply(toolBlock(0, "toolu_1", "lookup", `{"query":`)), messageDelta("tool_use", 2), messageStop())
	chunks := streamOf(t, testConfig(), events)
	if len(chunks) != 4 || chunks[0].ToolCall == nil || chunks[0].ToolCall.Function.Arguments != "{}" {
		t.Fatalf("chunks %#v", chunks)
	}
	var state []map[string]any
	if err := json.Unmarshal(chunks[1].ProviderState, &state); err != nil || len(state) != 1 || state[0]["id"] != "toolu_1" {
		t.Fatalf("provider state %s: %v", chunks[1].ProviderState, err)
	}
}

// consume returns as soon as a delta cannot be handed over, without reading further: the
// stream here never ends, so reading on would hang.
func TestACallerThatStopsReadingReleasesTheStream(t *testing.T) {
	for name, block := range map[string][]sseEvent{
		"text":     {blockStart(0, `{"type":"text","text":""}`), delta(0, "text_delta", "text", "Hi")},
		"thinking": {blockStart(0, `{"type":"thinking","thinking":"","signature":""}`), delta(0, "thinking_delta", "thinking", "Hm")},
	} {
		t.Run(name, func(t *testing.T) {
			body, writer := io.Pipe()
			t.Cleanup(func() { _ = writer.Close(); _ = body.Close() })
			go func() {
				for _, e := range reply(block) {
					_, _ = fmt.Fprintf(writer, "event: %s\ndata: %s\n\n", e.name, e.data)
				}
			}()
			res := &http.Response{Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: body}
			stream := ssestream.NewStream[anthropic.BetaRawMessageStreamEventUnion](ssestream.NewDecoder(res), nil)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			client := newClient(testConfig(), staticKey(houseKey), nil, "")
			done := make(chan struct{})
			go func() {
				defer close(done)
				_ = client.consume(ctx, stream, func() bool { return false }, func(llm.Chunk) error { return ctx.Err() }, houseKey, builtRequest{})
			}()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				_ = writer.Close()
				<-done
				t.Fatal("consume kept reading after the caller stopped")
			}
		})
	}
}

// finish hands over nothing after the first chunk the caller refuses and returns the
// refusal, so the stream ends on an error rather than a clean close; a response the caller
// abandoned leaves no request line, like a canceled one.
func TestFinishStopsAtTheFirstRefusedChunk(t *testing.T) {
	for refusedAt, want := range map[int]string{1: "tool call", 2: "provider state", 3: "finish reason"} {
		t.Run(want, func(t *testing.T) {
			calls, line := finishWithEmitRefusing(t, refusedAt)
			if calls != refusedAt || line != "" {
				t.Fatalf("refusing the %s: %d emits and log %q, want %d and none", want, calls, line, refusedAt)
			}
		})
	}
	calls, line := finishWithEmitRefusing(t, 0)
	if calls != 4 || strings.Count(line, "\n") != 1 || !strings.Contains(line, `msg="anthropic request"`) {
		t.Fatalf("an accepted response: %d emits and log %q, want 4 and one line", calls, line)
	}
}

// finishWithEmitRefusing runs finish over a one-call tool_use response, with an emit that
// refuses its refusedAt-th chunk with context.Canceled (0 refuses none), checks finish
// returns that refusal, and returns the emits tried and the log.
func finishWithEmitRefusing(t *testing.T, refusedAt int) (int, string) {
	t.Helper()
	var message anthropic.BetaMessage
	raw := `{"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5",` +
		`"content":[{"type":"tool_use","id":"toolu_1","name":"lookup","input":{}}],` +
		`"stop_reason":"tool_use","usage":{"input_tokens":10,"output_tokens":2}}`
	if err := json.Unmarshal([]byte(raw), &message); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	client := newClient(testConfig(), staticKey(houseKey), nil, "")
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	client.logger = func() *slog.Logger { return logger }
	calls := 0
	emit := func(llm.Chunk) error {
		calls++
		if calls == refusedAt {
			return context.Canceled
		}
		return nil
	}
	err := client.finish(&message, emit, builtRequest{})
	if refusedAt == 0 && err != nil || refusedAt > 0 && !errors.Is(err, context.Canceled) {
		t.Fatalf("finish refusing emit %d: %v", refusedAt, err)
	}
	return calls, buf.String()
}
