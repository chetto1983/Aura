//go:build db_integration

package runner

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// mailSend is a mail server's send as the bridge leaves its spec, keeping what it sends.
type mailSend struct {
	mu   sync.Mutex
	sent []string
	// answer is how the send ends, nil for one that goes out at once.
	answer func(context.Context) error
}

func (*mailSend) Spec() tools.Spec {
	spec := parkFixtureSpec("mail__send_message", true)
	spec.Destructive, spec.RecipientFields = true, []string{"to"}
	spec.DeclaresMessage, spec.MessageFields = true, []string{"subject", "body", "html_body"}
	spec.Parameters = json.RawMessage(`{"type":"object","properties":{"pin":{"type":"string","writeOnly":true}}}`)
	return spec
}

func (m *mailSend) Execute(ctx context.Context, raw json.RawMessage) (tools.ToolResult, error) {
	m.mu.Lock()
	m.sent = append(m.sent, string(raw))
	m.mu.Unlock()
	if m.answer != nil {
		if err := m.answer(ctx); err != nil {
			return tools.ToolResult{}, err
		}
	}
	return tools.ToolResult{Preview: "sent"}, nil
}

func (m *mailSend) calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.sent)
}

// A message is held on every profile that lets it run, with its fields on the record, and a fresh
// runner over the same stores answers it: accepted it leaves once, declined never.
func TestAMessageIsHeldAcrossARestart(t *testing.T) {
	pool := migratedRunnerPool(t)
	for _, profile := range []config.RuntimeProfile{config.ProfileSingleUserHardened, config.ProfileLocalTrusted, config.ProfileDev} {
		for action, sent := range map[string]int{askuser.ActionAccept: 1, askuser.ActionDecline: 0} {
			t.Run(string(profile)+" "+action, func(t *testing.T) {
				mail := &mailSend{}
				call := agenttest.MakeToolCall("M", "mail__send_message", `{"to":"anna@example.com","body":"Buongiorno","subject":"Offerta"}`)
				c := newContinuation(t, pool, []tools.Tool{mail}, []llm.ToolCall{call})
				on := func(r *Runner) {
					r.gateway = gateway.New(profile, toolinvocations.New(pool))
					r.gatewayOwnsToolStarts = r.gateway.OwnsToolStartRows()
				}
				on(c.r)
				token := c.park()["M"]
				if len(mail.calls()) != 0 {
					t.Fatal("the message left before it was approved")
				}

				restarted, _, _ := newParkIntegrationRunnerFor(t, pool, agenttest.NewFakeClient(
					agenttest.TextChunks("stop", "done"), agenttest.TextChunks("stop", "done")), []tools.Tool{mail})
				on(restarted)
				if rec := c.recordOf("M"); !reflect.DeepEqual(rec.MessageFields, []string{"subject", "body"}) || rec.Status != toolapprovals.StatusPending {
					t.Fatalf("record = %+v, want the message waiting with its fields", rec)
				}
				pending, err := restarted.pause.GetByToken(ownerCtx(), token)
				if err != nil {
					t.Fatal(err)
				}
				if card, ok := approvaltext.FromContext(pending.ResumeContext); !ok || !card.Message {
					t.Fatalf("the stored card = %+v, %v; want it marked a message", card, ok)
				}
				c.answer(restarted, token, action)
				for range 2 {
					if _, err := drain(restarted.Turn(ownerCtx(), c.convID, nil)); err != nil {
						t.Fatal(err)
					}
				}
				if got := mail.calls(); len(got) != sent {
					t.Fatalf("sent %q, want %d", got, sent)
				}
			})
		}
	}
}
