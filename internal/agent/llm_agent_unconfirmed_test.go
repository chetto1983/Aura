package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/mcp"
)

// What the pinned WhatsApp server answers a send, letter for letter.
const (
	sendUnconfirmedJSON = `{"outcome": "error", "code": "unconfirmed", "message": "WhatsApp did not confirm this send, so it may have gone out. Do not send it again before checking the chat.", "effect": "unknown"}`
	sendRefusedJSON     = `{"outcome": "rejected", "code": "not_connected", "message": "Nothing was sent: WhatsApp is not connected.", "effect": "none"}`
)

func declareMail(spec *tools.Spec) {
	spec.DeclaresMessage, spec.MessageFields, spec.RecipientFields = true, []string{"subject", "body"}, []string{"to"}
}

// A send nothing confirmed is neither done nor failed: the model is told not to repeat it, after
// the note on what the operator changed. One that provably did nothing is a plain failure.
func TestAMessageThatMayHaveGoneOut(t *testing.T) {
	for name, c := range map[string]struct {
		mail   mailTool
		status string
		says   string
	}{
		"the server cannot tell":      {mailTool{err: mcp.DecodeToolCallError("wa", "send_message", sendUnconfirmedJSON)}, "canceled", "it may have gone out"},
		"the server sent nothing":     {mailTool{err: mcp.DecodeToolCallError("wa", "send_message", sendRefusedJSON)}, "error", "WhatsApp is not connected"},
		"a server without an effect":  {mailTool{err: mcp.DecodeToolCallError("wa", "send_message", "boom")}, "canceled", "boom"},
		"the transport was lost":      {mailTool{err: io.ErrUnexpectedEOF}, "canceled", "unexpected EOF"},
		"the send's time ran out":     {mailTool{err: context.DeadlineExceeded}, "canceled", "deadline exceeded"},
		"the run was stopped":         {mailTool{err: context.Canceled}, "canceled", "context canceled"},
		"the client broke afterwards": {mailTool{panics: true}, "canceled", "panic: nil map"},
	} {
		t.Run(name, func(t *testing.T) {
			read, end := runEditedMail(t, &c.mail, func(*preludeOptions, *tools.ApprovedCall) { declareMail(&c.mail.spec) })
			if end.Status != c.status || end.Error == "" {
				t.Errorf("the call ended %q with error %q, want %q", end.Status, end.Error, c.status)
			}
			note, result := cutNote(t, read)
			if !strings.HasPrefix(note, editedNote) || !strings.Contains(result, c.says) ||
				strings.Contains(result, tools.UnconfirmedMessage) != (c.status == "canceled") {
				t.Errorf("the model read %q and then %q", note, result)
			}
			if len(c.mail.ran) != 1 {
				t.Errorf("sent %d times, want once", len(c.mail.ran))
			}
		})
	}
}

// A write that is no message fails as its tool says, unless its own context stopped it half way:
// then it may have acted too. A read never has.
func TestAWriteStoppedHalfWay(t *testing.T) {
	for name, c := range map[string]struct {
		mutating, stopped, want bool
	}{
		"a write stopped while it ran": {true, true, true},
		"a write that failed":          {true, false, false},
		"a read stopped while it ran":  {false, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tool := evidenceTool{mutating: c.mutating, execute: func(context.Context) (tools.ToolResult, error) {
				if c.stopped {
					cancel()
				}
				return tools.ToolResult{}, io.ErrClosedPipe
			}}
			res, err, _ := (&LlmAgent{}).executeTool(ctx, tool, json.RawMessage(`{}`), nil)
			if tools.IsUnconfirmed(err) != c.want || !errors.Is(err, io.ErrClosedPipe) {
				t.Fatalf("executeTool = %+v, %v; want unconfirmed %v", res, err, c.want)
			}
		})
	}
}

// A send that left its turn and then failed reads the same from tool_poll, and only its end is
// recorded: nothing says it is over while it runs.
func TestAMessageThatFailsInTheBackground(t *testing.T) {
	calls := tools.NewBackgroundCalls()
	defer stopBackground(t, calls)
	settled := make(chan tools.BackgroundCallCompletion, 1)
	calls.SetCompletionHook(func(c tools.BackgroundCallCompletion) { settled <- c })
	release := make(chan struct{})
	mail := &mailTool{spec: fixtureSpec("mail__send_message", true), log: &execLog{},
		err: mcp.DecodeToolCallError("wa", "send_message", sendUnconfirmedJSON), hold: release}
	declareMail(&mail.spec)
	ctx := tools.WithToolCallContext(ownerCtx(), "s", "c", t.TempDir(), 4096)
	ctx = context.WithValue(ctx, backgroundLimitsKey{}, backgroundLimits{window: 5 * time.Millisecond, ceiling: time.Minute})
	var ended error
	res, err, promoted := (&LlmAgent{background: calls}).executeTool(ctx, mail, json.RawMessage(`{"to":"anna@example.com"}`),
		func(_ context.Context, _ tools.ToolResult, callErr error) { ended = callErr })
	if !promoted || err != nil || !strings.Contains(res.Preview, "in_progress") || res.Cancelled() {
		t.Fatalf("a slow send = %+v, %v; want it moved to the background", res, err)
	}
	close(release)
	c := <-settled
	args, _ := json.Marshal(map[string]string{"task_id": c.TaskID})
	_, err = (&tools.ToolPoll{Calls: calls}).Execute(ctx, args)
	if !tools.IsUnconfirmed(ended) || !tools.IsUnconfirmed(err) || !strings.Contains(err.Error(), tools.UnconfirmedMessage) {
		t.Fatalf("the send ended %v and tool_poll read %v, want both unconfirmed", ended, err)
	}
}
