package runner

import (
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/steer"
)

// Only the person's own words let the model send again to somebody an unconfirmed message was for: a
// message, a steer, an edited message, the answer to a question. A button and Aura's own notices do
// not.
func TestWhatCountsAsThePersonWriting(t *testing.T) {
	spec := parkFixtureSpec("mail__send_message", true)
	spec.Destructive, spec.RecipientFields, spec.DeclaresMessage = true, []string{"to"}, true
	args := json.RawMessage(`{"to":"anna@example.com"}`)
	msg := "write to her again"
	steered := func(source string) func(*openHarness) error {
		return func(h *openHarness) error {
			ev := &agent.Event{Actions: agent.Actions{SteerDelta: map[string]any{"steers": []map[string]any{
				{"source": source, "delivery": "tool_result_append", "text": msg}}}}}
			return h.r.persistSteerTurn(ownedCtx(), &turnTracker{convID: h.convID}, ev)
		}
	}
	answered := func(action string, resume string) func(*openHarness) error {
		return func(h *openHarness) error {
			h.r.hearAnswer(askuser.Pending{ConversationID: h.convID, ResumeContext: json.RawMessage(resume)}, ResponseInput{Action: action, Content: "yes"})
			return nil
		}
	}
	for name, c := range map[string]struct {
		does  func(*openHarness) error
		frees bool
	}{
		"a message":           {func(h *openHarness) error { _, err := drain(h.r.Turn(ownedCtx(), h.convID, &msg)); return err }, true},
		"a turn without one":  {func(h *openHarness) error { _, err := drain(h.r.Turn(ownedCtx(), h.convID, nil)); return err }, false},
		"an edit":             {func(h *openHarness) error { return h.r.CloseParkedTurnForEdit(ownedCtx(), h.convID, 1) }, true},
		"a steer":             {steered("web"), true},
		"a notice of Aura's":  {steered(steer.SourceTool), false},
		"an answer":           {answered(askuser.ActionAccept, `{}`), true},
		"a declined question": {answered(askuser.ActionDecline, `{}`), false},
		"a card's button":     {answered(askuser.ActionAccept, `{"type":"tool_approval"}`), false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			h.r.gateway = gateway.New(config.ProfileDev, nil)
			h.r.gateway.SendUnconfirmed(ownedCtx(), h.convID, spec, args)
			if err := c.does(h); err != nil {
				t.Fatal(err)
			}
			review, err := h.r.gateway.Review(tools.WithToolCallContext(ownedCtx(), h.convID, "c", "", 0), spec, args, gateway.ReservationKey{ConversationID: h.convID, ToolCallID: "c"}, nil)
			if err != nil || review.Denied == c.frees {
				t.Fatalf("another send is denied: %v, %v; want %v", review.Denied, err, !c.frees)
			}
		})
	}
}
