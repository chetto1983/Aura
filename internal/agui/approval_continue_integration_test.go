//go:build db_integration

// The server's own continuation of an answered conversation, on the real Runner and stores:
//
//	go test -tags db_integration -race ./internal/agui -run 'TestThePanel' -count=1
package agui

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// decide answers a card as the panel does for a conversation that is not open.
func (h *parkedHTTP) decide(token, action, want string) {
	h.t.Helper()
	content := ""
	if action == askuser.ActionAccept {
		content = h.firstOption(token)
	}
	code, body := h.post("/api/approvals/"+token+"/resolve", `{"action":"`+action+`","content":"`+content+`","continue":true}`)
	if code != http.StatusOK || !strings.Contains(body, `"outcome":"`+want+`"`) {
		h.t.Fatalf("%s = %d %s, want %s", action, code, body, want)
	}
}

// settled waits until the server has nothing left to continue and no run is live.
func (h *parkedHTTP) settled() {
	h.t.Helper()
	h.server.WaitBackground()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, live := h.server.runs.LiveForThread(localIdentityID, h.convID); !live {
			return
		}
		if time.Now().After(deadline) {
			h.t.Fatal("the conversation's run never ended")
		}
	}
}

func (h *parkedHTTP) wantModelCalls(want int) {
	h.t.Helper()
	if got := len(h.client.RecordedRequests()); got != want {
		h.t.Fatalf("model calls = %d, want %d", got, want)
	}
}

// fillRuns takes every slot for a run, and returns what gives them back.
func (h *parkedHTTP) fillRuns() (free func()) {
	h.t.Helper()
	var held []*RunSession
	for i := range defaultRunMaxLive {
		sess, err := h.server.runs.Start(runParams{
			runID: "run-held-" + strconv.Itoa(i), threadID: "held-" + strconv.Itoa(i), identityID: localIdentityID, cancel: func() {},
		})
		if err != nil {
			h.t.Fatal(err)
		}
		held = append(held, sess)
	}
	return func() {
		for _, sess := range held {
			sess.finish()
		}
	}
}

func parkedTwo(t *testing.T, rounds ...agenttest.FakeTurn) (*parkedHTTP, map[string]string, int) {
	t.Helper()
	h := newParkedHTTP(t, true, &parkedSkill{}, append([]agenttest.FakeTurn{gatedRound(
		agenttest.MakeToolCall("G1", "skill_manage", deleteFirst),
		agenttest.MakeToolCall("G2", "skill_manage", deleteSecond),
	)}, rounds...)...)
	h.run(h.userRun("remove both skills"))
	return h, h.cards(), h.parkedSeq()
}

// Only the last decision runs the conversation, whichever it is: here a decline after an accept.
func TestThePanelsLastDecisionRunsTheConversation(t *testing.T) {
	h, cards, seq := parkedTwo(t, answerWith("F", "One deleted."), answerWith("F2", "Too much."))
	h.decide(cards["G1"], askuser.ActionAccept, "pending")
	h.settled()
	h.wantModelCalls(1)

	h.decide(cards["G2"], askuser.ActionDecline, "continued")
	h.settled()
	if !h.skill.ranOnly(deleteFirst) {
		t.Fatalf("runs = %v, want the approved delete once", h.skill.runs())
	}
	if got := h.statuses(seq); got["G1"] != toolapprovals.StatusDone || got["G2"] != toolapprovals.StatusDeclined {
		t.Fatalf("records = %v", got)
	}
	h.wantModelCalls(2)
	if _, thread := h.get("/threads/" + h.convID + "/messages"); !strings.Contains(thread, "One deleted.") {
		t.Fatalf("the conversation does not hold Aura's answer: %s", thread)
	}
}

// With only declines there is no call to run, and the model still reads them, once.
func TestThePanelsDeclinesAreAnsweredOnce(t *testing.T) {
	h, cards, _ := parkedTwo(t, answerWith("F", "Nothing deleted."), answerWith("F2", "Too much."))
	h.decide(cards["G1"], askuser.ActionDecline, "pending")
	h.decide(cards["G2"], askuser.ActionDecline, "continued")
	h.settled()
	h.wantModelCalls(2)
	if !h.server.continueAnswered(ownerCtx(), h.convID) {
		t.Fatal("the server took no charge")
	}
	h.settled()
	h.wantModelCalls(2)
	if len(h.skill.runs()) != 0 {
		t.Fatalf("runs = %v, want none", h.skill.runs())
	}
}

// The panel's run waits for a slot; meanwhile the conversation goes on without it.
func TestThePanelsRunIsNotASecondOne(t *testing.T) {
	message := "leave them"
	for name, tc := range map[string]struct {
		action string
		msg    *string
		ran    int
	}{
		"another surface ran the accepted calls": {action: askuser.ActionAccept, ran: 2},
		"another surface answered the declines":  {action: askuser.ActionDecline},
		"a message closed the accepted calls":    {action: askuser.ActionAccept, msg: &message},
		"a message came after the declines":      {action: askuser.ActionDecline, msg: &message},
	} {
		t.Run(name, func(t *testing.T) {
			h, cards, seq := parkedTwo(t, answerWith("F", "Done."), answerWith("F2", "Too much."))
			free := h.fillRuns()
			h.decide(cards["G1"], tc.action, "pending")
			h.decide(cards["G2"], tc.action, "continued")
			for _, err := range h.server.run.Turn(operationCtx(t, ownerCtx(), h.convID), h.convID, tc.msg) {
				if err != nil {
					t.Fatal(err)
				}
			}
			free()
			h.settled()
			h.wantModelCalls(2)
			if got := len(h.skill.runs()); got != tc.ran {
				t.Fatalf("the skill ran %d times, want %d: %v", got, tc.ran, h.statuses(seq))
			}
		})
	}
}
