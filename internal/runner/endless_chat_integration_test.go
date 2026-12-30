//go:build db_integration

package runner

import (
	"errors"
	"testing"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// inTheMainChat moves c to the main chat of the local identity, which the test deletes at its end.
func (c *continuation) inTheMainChat() {
	c.t.Helper()
	main, err := c.conv.EnsureMain(ownerCtx(), localIdentityID)
	if err != nil {
		c.t.Fatal(err)
	}
	c.convID = main.ID
	c.t.Cleanup(func() { c.exec(`DELETE FROM aura.conversations WHERE id=$1`, main.ID) })
}

// clear is /clear as the API calls it: a chat somebody else holds is busy.
func (c *continuation) clear() error {
	unlock, free := c.r.TryLockThread(ownerCtx(), c.convID)
	if !free {
		return ErrThreadBusy
	}
	defer unlock()
	_, err := c.r.ClearConversation(WithThreadLockHeld(ownerCtx()), c.convID)
	return err
}

// A card drawn before the update still names "for this conversation" in the main chat. The yes is
// taken, the call runs once, its record says once, and the next one shows a card.
func TestAnOldCardOfTheMainChatIsApprovedOnce(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG}, agenttest.ToolCallTurn(callG2))
	c.inTheMainChat()
	token := c.park()["G"]
	const session = "gateway_scope:session:skill_manage delete"
	c.exec(`UPDATE aura.paused_states SET options = options || jsonb_build_array(
		jsonb_build_object('label', 'Approve skill_manage delete for this conversation', 'value', $2::text)) WHERE token=$1`, token, session)
	if _, err := c.r.SubmitAnswer(ownerCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: session}); err != nil {
		t.Fatalf("the yes is refused: %v", err)
	}
	if got := readRecord(t, c.pool, token); got.status != string(toolapprovals.StatusAccepted) || got.scope != string(gateway.ScopeOnce) {
		t.Errorf("record = %+v, want accepted once", got)
	}
	c.next(c.r)
	if c.ran.Load() != 1 || c.recordOf("G2").Status != toolapprovals.StatusPending {
		t.Errorf("%d calls ran and the second is %s, want one and a card", c.ran.Load(), c.recordOf("G2").Status)
	}
}

// In a chat that ends the answer lasts until /clear. The clear is refused as long as the approved
// call has to run, however the two race, and a restart ends the answer too.
func TestAClearEndsTheSessionAnswerOfASecondaryChat(t *testing.T) {
	c := newContinuation(t, migratedRunnerPool(t), nil, []llm.ToolCall{callG},
		agenttest.ToolCallTurn(callG2), agenttest.TextChunks("stop", "ok"))
	token := c.park()["G"]
	answer := ResponseInput{Action: askuser.ActionAccept, Content: optionValueAs(t, ownerCtx(), c.r.pause, token, gateway.ScopeSession)}
	accepted := make(chan error, 1)
	go func() {
		for {
			if _, err := c.r.SubmitAnswer(ownerCtx(), token, answer); !errors.Is(err, ErrThreadBusy) {
				accepted <- err
				return
			}
		}
	}()
	for waiting := true; waiting; {
		select {
		case err := <-accepted:
			if err != nil {
				t.Fatal(err)
			}
			waiting = false
		default:
		}
		if err := c.clear(); !errors.Is(err, ErrCardWaiting) && !errors.Is(err, ErrThreadBusy) {
			t.Fatalf("a clear beside the answer = %v, want it refused", err)
		}
	}
	c.next(c.r)
	if c.ran.Load() != 2 {
		t.Fatalf("%d calls ran, want the approved one and the one the answer covers", c.ran.Load())
	}
	if needsGatedCard(t, c.r, ownerCtx(), c.convID) {
		t.Fatal("the answer ended before the clear")
	}
	restarted, _, _ := newParkIntegrationRunnerFor(t, c.pool, agenttest.NewFakeClient(), nil)
	if !needsGatedCard(t, restarted, ownerCtx(), c.convID) {
		t.Error("the answer outlives a restart")
	}
	if err := c.clear(); err != nil {
		t.Fatal(err)
	}
	if !needsGatedCard(t, c.r, ownerCtx(), c.convID) {
		t.Error("the answer outlives the clear")
	}
}
