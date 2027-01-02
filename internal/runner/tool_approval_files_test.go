package runner

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// fileSend is a server's send of a message with a file, whose content a test changes: "" is a file that
// is gone.
type fileSend struct {
	file string
	sent int
}

func (*fileSend) Spec() tools.Spec {
	return tools.Spec{
		Name: "mail__send_file", Summary: "Send a file.", Parameters: json.RawMessage(`{"type":"object"}`), Destructive: true,
		RecipientFields: []string{"to"}, DeclaresMessage: true, MessageFields: []string{"subject"},
	}
}

func (f *fileSend) Execute(context.Context, json.RawMessage) (tools.ToolResult, error) {
	f.sent++
	return tools.ToolResult{Preview: "sent"}, nil
}

func (f *fileSend) BindFiles(context.Context, json.RawMessage) (tools.CallFiles, error) {
	if f.file == "" {
		return tools.CallFiles{}, tools.WrongFileError("there is no file at this path")
	}
	return tools.CallFiles{Binding: f.file}, nil
}

func (f *fileSend) ReadCallFile(context.Context, json.RawMessage, int) ([]byte, error) {
	return []byte(f.file), nil
}

// A send whose result was never saved may have gone out. The turn after it says so, even when the file is
// no longer the approved one: the call left accepted before it ran, so nothing reads its file again and
// nobody is told that nothing was sent.
func TestASendThatLostItsResultIsNeverCalledUnsent(t *testing.T) {
	for name, later := range map[string]string{"the file is gone": "", "the file changed": "two", "the file is the same": "one"} {
		t.Run(name, func(t *testing.T) {
			const args = `{"to":"anna@example.com","photo":"/workspace/prova.png"}`
			mail := &fileSend{file: "one"}
			h := newOpenHarness(t)
			h.r.registry.Register(mail)
			h.records.add(toolapprovals.Record{
				ID: "rec-1", Status: toolapprovals.StatusAccepted, DecidedAt: time.Now(), ConversationID: h.convID, PauseToken: "rec-1",
				ToolCallID: "G", AssistantSeq: openParkedSeq, ToolName: mail.Spec().Name, Binding: "one", MessageFields: []string{},
				ExecuteArgs: json.RawMessage(args), Fingerprint: tools.CallFingerprint(json.RawMessage(args)),
			})
			saves := h.r.resumeCommitter
			h.failOutcomes()
			if _, err := drain(h.r.Turn(ownedCtx(), h.convID, nil)); err == nil || mail.sent != 1 {
				t.Fatalf("sent %d, %v; want it sent and its result not saved", mail.sent, err)
			}

			h.r.resumeCommitter, mail.file = saves, later
			if _, err := drain(h.r.Turn(ownedCtx(), h.convID, nil)); err != nil {
				t.Fatal(err)
			}
			h.conv.mu.Lock()
			defer h.conv.mu.Unlock()
			var answers []string
			for _, turn := range h.conv.turns[h.convID] {
				if turn.Role == llm.RoleTool && turn.ToolCallID == "G" {
					answers = append(answers, turn.Content)
				}
			}
			if status := h.records.status("rec-1"); mail.sent != 1 || status != toolapprovals.StatusUnknown {
				t.Errorf("sent %d, record %s; want it sent once and unknown", mail.sent, status)
			}
			if len(answers) != 1 || !strings.HasSuffix(answers[0], tools.UnconfirmedMessage) || strings.Contains(answers[0], "nothing was sent") {
				t.Errorf("the model read %q, want once that it may have gone out", answers)
			}
		})
	}
}
