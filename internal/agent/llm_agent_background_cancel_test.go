package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
)

// slowTool runs until it is stopped, or until it finishes on its own.
type slowTool struct {
	spec     tools.Spec
	finish   chan struct{}
	deaf     bool // its server goes on although the call was cancelled
	finished chan struct{}
}

func (s *slowTool) Spec() tools.Spec { return s.spec }

func (s *slowTool) Execute(ctx context.Context, _ json.RawMessage) (tools.ToolResult, error) {
	defer close(s.finished)
	select {
	case <-s.finish:
	case <-ctx.Done():
		if !s.deaf {
			return tools.ToolResult{}, ctx.Err()
		}
	}
	return tools.ToolResult{Preview: "sent"}, nil
}

// What the model reads when it cancels a call that runs in the background: never that nothing happened
// if the call may have acted, and that it went out if it did. After a message nothing confirmed the
// recipient is held, however often the model asks again.
func TestCancellingACallInTheBackground(t *testing.T) {
	args := json.RawMessage(`{"to":"anna@example.com","body":"Ciao"}`)
	message := fixtureSpec("mail__send_message", true)
	message.Destructive = true
	declareMail(&message)
	for name, c := range map[string]struct {
		spec     tools.Spec
		deaf     bool
		finished bool // before the cancel
		says     string
		held     bool
	}{
		"a message":                          {spec: message, says: tools.UnconfirmedMessage, held: true},
		"another write":                      {spec: fixtureSpec("board_write", true), says: "may have acted"},
		"a read":                             {spec: fixtureSpec("read_notes", false), says: "it has no result"},
		"a message that ends as it is asked": {spec: message, deaf: true, says: "sent"},
		"a message that had gone out":        {spec: message, finished: true, says: "sent"},
	} {
		t.Run(name, func(t *testing.T) {
			calls := tools.NewBackgroundCalls()
			defer stopBackground(t, calls)
			a := &LlmAgent{background: calls, gateway: gateway.New(config.ProfileDev, nil), ledgerConvID: "s"}
			tool := &slowTool{spec: c.spec, deaf: c.deaf, finish: make(chan struct{}), finished: make(chan struct{})}
			ctx := tools.WithToolCallContext(personCtx(), "s", "c", t.TempDir(), 4096)
			ctx = context.WithValue(ctx, backgroundLimitsKey{}, backgroundLimits{window: 5 * time.Millisecond, ceiling: time.Minute})
			res, err, promoted := a.executeTool(ctx, tool, args, nil)
			var notice struct {
				TaskID string `json:"task_id"`
			}
			if err != nil || !promoted || json.Unmarshal([]byte(res.Preview), &notice) != nil {
				t.Fatalf("the slow call = %+v, %v; want it in the background", res, err)
			}
			if c.finished {
				close(tool.finish)
				<-tool.finished
			}
			cancel := func() string {
				raw, _ := json.Marshal(map[string]any{"task_id": notice.TaskID, "cancel": true})
				res, err := (&tools.ToolPoll{Calls: calls}).Execute(ctx, raw)
				if err != nil {
					return err.Error()
				}
				return res.Preview
			}
			if read := cancel(); !strings.Contains(read, c.says) || strings.Contains(read, "Nothing is delivered") {
				t.Fatalf("the model reads %q, want %q", read, c.says)
			}
			if read := cancel(); !strings.Contains(read, "unknown task_id") || !strings.Contains(read, "may have acted") {
				t.Errorf("a second cancel reads %q", read)
			}
			review, err := a.gateway.Review(ctx, c.spec, args, gateway.ReservationKey{ConversationID: "s", ToolCallID: "d"}, nil)
			if err != nil || review.Denied != c.held {
				t.Errorf("another send is refused: %v, %v; want %v", review.Denied, err, c.held)
			}
		})
	}
}
