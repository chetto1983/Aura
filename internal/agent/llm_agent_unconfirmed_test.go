package agent

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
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
		"the call never left":         {mailTool{err: mcp.NotSent(errors.New("mcp has no session"))}, "error", "has no session"},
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

// Two identical messages approved together leave once, and the second does not read as sent.
func TestTheSameMessageApprovedTwice(t *testing.T) {
	const args = `{"to":"anna@example.com","subject":"Offerta","body":"Ciao"}`
	mail := &mailTool{spec: fixtureSpec("mail__send_message", true), log: &execLog{}, res: tools.ToolResult{Preview: "sent"}}
	mail.spec.Destructive = true
	declareMail(&mail.spec)
	calls := make([]llm.ToolCall, 2)
	for i, id := range []string{"M1", "M2"} {
		calls[i] = toolCall(id, "mail__send_message", args)
	}
	f := newPreludeFixture(t, preludeOptions{
		history: parkedHistory(calls), registry: func(r *tools.Registry, _ *execLog) { r.Register(mail) },
		approved: []tools.ApprovedCall{approvedCall("M1", "mail__send_message", args), approvedCall("M2", "mail__send_message", args)},
	})
	f.agent.gateway.SetOperationRegistry(&replayingOperationRegistry{})
	ctx, err := idempotency.WithOperation(personCtx(), idempotency.Operation{
		Key:         idempotency.OperationKey{IdentityID: identityctx.IdentityID(personCtx()), Scope: idempotency.ScopeHTTPMutation, Key: "run"},
		Fingerprint: sha256.Sum256([]byte("run")), ClaimToken: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	ends := map[string]*ToolInvocation{}
	for _, ev := range f.run(t, ctx) {
		if ti := ev.Actions.ToolInvocation; ti != nil && ti.Event == ToolInvocationEnd {
			ends[ti.ToolCallID] = ti
		}
	}
	if first := ends["M1"]; first == nil || first.Status != "ok" || first.ResultPreview != "sent" || len(mail.ran) != 1 {
		t.Fatalf("the first = %+v after %d sends, want it sent once", first, len(mail.ran))
	}
	if second := ends["M2"]; second == nil || !second.Refused || second.RefusalCode != gateway.RefusalSentAlready ||
		!strings.Contains(second.HistoryContent, "not sent twice") {
		t.Fatalf("the second = %+v, want it refused as sent already", second)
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
