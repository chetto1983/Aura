//go:build db_integration

// The server's own continuation of an answered conversation, on the real Runner and stores:
//
//	go test -tags db_integration -race ./internal/agui -run 'TestThePanel|TestTheThread' -count=1
package agui

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
	return parkedTwoWith(t, &parkedSkill{}, rounds...)
}

func parkedTwoWith(t *testing.T, skill *parkedSkill, rounds ...agenttest.FakeTurn) (*parkedHTTP, map[string]string, int) {
	t.Helper()
	h := newParkedHTTP(t, true, skill, append([]agenttest.FakeTurn{gatedRound(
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
	if !h.server.continueAnswered(ownerCtx(), h.convID, 0) {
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

// The thread answers without asking the server to go on. Whoever comes first runs the calls, and the
// page's own request, however late, adds no answer. The page that never comes costs its real wait.
func TestTheThreadsAnswersRunOnce(t *testing.T) {
	for name, pageComes := range map[string]bool{"the page goes on": true, "the page never comes": false} {
		t.Run(name, func(t *testing.T) {
			h, cards, seq := parkedTwo(t, answerWith("F", "Both deleted."), answerWith("F2", "Too much."))
			for _, id := range []string{"G1", "G2"} {
				if code, body := h.resolve(cards[id], askuser.ActionAccept); code != http.StatusOK || strings.Contains(body, "continued") {
					t.Fatalf("resolve %s = %d %s", id, code, body)
				}
			}
			if pageComes {
				h.run(h.continueRun())
			}
			h.settled()
			h.wantModelCalls(2)
			if code, body := h.post("/agent/run", h.continueRun()); code != http.StatusNoContent || body != "" {
				t.Fatalf("a late page = %d %q, want nothing to do", code, body)
			}
			h.wantModelCalls(2)
			if got := len(h.skill.runs()); got != 2 {
				t.Fatalf("the skill ran %d times, want 2: %v", got, h.statuses(seq))
			}
		})
	}
}

// A record stored after the last decline reads as its reply (ContinuationDue). The open thread's own
// run is not asked that question, and still answers.
func TestTheThreadAnswersItsDeclinesPastARecord(t *testing.T) {
	h, cards, _ := parkedTwo(t, answerWith("F", "Nothing deleted."))
	for _, id := range []string{"G1", "G2"} {
		if code, body := h.resolve(cards[id], askuser.ActionDecline); code != http.StatusOK {
			t.Fatalf("resolve %s = %d %s", id, code, body)
		}
	}
	store := conversations.New(h.pool, conversations.Config{RunDir: t.TempDir(), TurnCapBytes: 65536})
	if err := store.AppendTurn(ownerCtx(), conversations.AppendTurnParams{
		ConversationID: h.convID, Role: llm.RoleAssistant, Content: "A reminder went out.",
	}); err != nil {
		t.Fatal(err)
	}
	if raw := h.run(h.continueRun()); !strings.Contains(raw, "Nothing deleted.") {
		t.Fatalf("the thread's run = %s, want the reply to the declines", raw)
	}
	h.wantModelCalls(2)
}

// A draft whose review is over is on no list, so the mail is the last card the person sees.
func TestThePanelsAnswerBesideAnExpiredDraftRunsTheCall(t *testing.T) {
	h := newParkedHTTP(t, true, &parkedSkill{}, agenttest.ToolCallTurn(
		agenttest.MakeToolCall("S", "whatsapp__send_message", `{"recipient":"12345","message":"ciao"}`),
		agenttest.MakeToolCall("G1", "skill_manage", deleteFirst),
	), answerWith("F", "One deleted."), answerWith("F2", "Too much."))
	h.run(h.userRun("remove the skill and write to them"))
	if err := db.WithIdentityTxRaw(ownerCtx(), h.pool, localIdentityID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ownerCtx(), `UPDATE aura.message_drafts SET expires_at = now() - interval '1 minute' WHERE conversation_id=$1`, h.convID)
		if err == nil && tag.RowsAffected() != 1 {
			err = fmt.Errorf("%d drafts, want one", tag.RowsAffected())
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	h.decide(h.cards()["G1"], askuser.ActionAccept, "continued")
	h.settled()
	h.wantModelCalls(2)
	if !h.skill.ranOnly(deleteFirst) {
		t.Fatalf("runs = %v, want the approved delete once", h.skill.runs())
	}
}

// A background worker's question neither holds the conversation's own call nor continues it,
// whichever is answered first.
func TestThePanelsAnswerBesideAWorkersQuestion(t *testing.T) {
	for name, workerFirst := range map[string]bool{"worker first": true, "worker last": false} {
		t.Run(name, func(t *testing.T) {
			h := newParkedHTTP(t, true, &parkedSkill{}, gatedRound(agenttest.MakeToolCall("G1", "skill_manage", deleteFirst)),
				answerWith("F", "One deleted."), answerWith("F2", "Too much."))
			h.run(h.userRun("remove the skill"))
			worker := uuid.NewString()
			if err := askuser.New(h.pool).Insert(ownerCtx(), askuser.InsertParams{
				Token: worker, ConversationID: h.convID, Kind: tools.KindClarification, Question: "Which folder?", ToolCallID: "W",
				OwningWorkerID: new("job"), ResumeContext: []byte(`{"allowed_decisions":["accept","decline","cancel"]}`),
			}); err != nil {
				t.Fatal(err)
			}
			answerWorker := func(want string) {
				code, body := h.post("/api/approvals/"+worker+"/resolve", `{"action":"accept","content":"docs","continue":true}`)
				if code != http.StatusOK || !strings.Contains(body, `"outcome":"`+want+`"`) {
					t.Fatalf("worker = %d %s, want %s", code, body, want)
				}
				h.settled()
			}
			if workerFirst {
				answerWorker("pending")
				h.wantModelCalls(1)
			}
			h.decide(h.cards()["G1"], askuser.ActionAccept, "continued")
			h.settled()
			if !workerFirst {
				answerWorker("approved")
			}
			h.wantModelCalls(2)
			if !h.skill.ranOnly(deleteFirst) {
				t.Fatalf("runs = %v, want the approved delete once", h.skill.runs())
			}
		})
	}
}
