package runner

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/steer"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// Only the person's own words let the model send again to somebody an unconfirmed message was for: a
// message, a steer, an edited message, the answer to a question. A button and Aura's own notices do
// not, nor does a steer typed before the message was known to be unconfirmed.
func TestWhatCountsAsThePersonWriting(t *testing.T) {
	msg := "write to her again"
	steered := func(source string, typed time.Duration) func(*openHarness) error {
		return func(h *openHarness) error {
			ev := &agent.Event{Actions: agent.Actions{SteerDelta: map[string]any{"steers": []map[string]any{
				{"source": source, "delivery": "tool_result_append", "text": msg, "arrived": time.Now().Add(typed)}}}}}
			return h.r.persistSteerTurn(ownedCtx(), &turnTracker{convID: h.convID}, ev)
		}
	}
	answered := func(action string, resume string) func(*openHarness) error {
		return func(h *openHarness) error {
			h.r.hearAnswer(askuser.Pending{ConversationID: h.convID, ResumeContext: json.RawMessage(resume)}, ResponseInput{Action: action, Content: "yes"})
			return nil
		}
	}
	leftOver := func(typed time.Duration) func(*openHarness) error {
		return func(h *openHarness) error {
			input := leftoverTurnInput([]steer.Message{{Source: "web", Text: msg, Arrived: time.Now().Add(typed)}})
			_, err := drain(h.r.runTurn(ownedCtx(), h.convID, input))
			return err
		}
	}
	for name, c := range map[string]struct {
		does  func(*openHarness) error
		frees bool
	}{
		"a message": {func(h *openHarness) error { _, err := drain(h.r.Turn(ownedCtx(), h.convID, &msg)); return err }, true},
		"a message that waited for the turn before": {func(h *openHarness) error {
			turn := h.r.Turn(ownedCtx(), h.convID, &msg)
			h.r.gateway.SendUnconfirmed(ownedCtx(), h.convID, mailToAnna.Spec(), argsToAnna)
			_, err := drain(turn)
			return err
		}, false},
		"a turn without one":  {func(h *openHarness) error { _, err := drain(h.r.Turn(ownedCtx(), h.convID, nil)); return err }, false},
		"an edit":             {func(h *openHarness) error { return h.r.CloseParkedTurnForEdit(ownedCtx(), h.convID, 1) }, true},
		"a steer":             {steered("web", 0), true},
		"an earlier steer":    {steered("web", -time.Minute), false},
		"a notice of Aura's":  {steered(steer.SourceTool, 0), false},
		"a steer left over":   {leftOver(0), true},
		"an earlier leftover": {leftOver(-time.Minute), false},
		"an answer":           {answered(askuser.ActionAccept, `{}`), true},
		"a declined question": {answered(askuser.ActionDecline, `{}`), false},
		"a card's button":     {answered(askuser.ActionAccept, `{"type":"tool_approval"}`), false},
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			h.r.gateway = gateway.New(config.ProfileDev, nil)
			h.r.gateway.SendUnconfirmed(ownedCtx(), h.convID, mailToAnna.Spec(), argsToAnna)
			if err := c.does(h); err != nil {
				t.Fatal(err)
			}
			if held := h.holdsAnna(t); held == c.frees {
				t.Fatalf("another send is refused: %v, want %v", held, !c.frees)
			}
		})
	}
}

// The message, or the edit, that finds a send cut short by a crash was written without knowing of it.
func TestTheWordsThatRecoverAnUnconfirmedSendDoNotFreeIt(t *testing.T) {
	msg := "are you there?"
	for name, does := range map[string]func(*openHarness) error{
		"a message": func(h *openHarness) error { _, err := drain(h.r.Turn(ownedCtx(), h.convID, &msg)); return err },
		"an edit":   func(h *openHarness) error { return h.r.CloseParkedTurnForEdit(ownedCtx(), h.convID, 1) },
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			h.r.gateway = gateway.New(config.ProfileDev, nil)
			h.r.registry.Register(mailToAnna)
			h.records.add(toolapprovals.Record{
				ID: "rec", Status: toolapprovals.StatusRunning, DecidedAt: time.Now(),
				ConversationID: h.convID, PauseToken: "rec", ToolCallID: "G", AssistantSeq: openParkedSeq,
				ToolName: mailToAnna.Spec().Name, ExecuteArgs: argsToAnna, MessageFields: []string{},
			})
			if err := does(h); err != nil {
				t.Fatal(err)
			}
			if !h.holdsAnna(t) {
				t.Fatal("the words that found the lost send let the model repeat it")
			}
		})
	}
}

var (
	argsToAnna = json.RawMessage(`{"to":"anna@example.com"}`)
	mailToAnna = func() *parkFixtureTool {
		spec := parkFixtureSpec("mail__send_message", true)
		spec.Destructive, spec.RecipientFields, spec.DeclaresMessage = true, []string{"to"}, true
		return &parkFixtureTool{spec: spec}
	}()
)

// holdsAnna is whether another message to Anna is refused.
func (h *openHarness) holdsAnna(t *testing.T) bool {
	t.Helper()
	review, err := h.r.gateway.Review(tools.WithToolCallContext(ownedCtx(), h.convID, "c", "", 0), mailToAnna.Spec(), argsToAnna,
		gateway.ReservationKey{ConversationID: h.convID, ToolCallID: "c"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return review.Denied
}
