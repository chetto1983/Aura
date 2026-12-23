package runner

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// parkOwner is the identity mustCreate gives a test conversation.
const parkOwner = "00000000-0000-0000-0000-000000000001"

// gatedBrief is the card's short "what" of gatedDeleteArgs.
const gatedBrief = "(args: action: delete; name: obsolete-skill)"

// gatedUnknown is what the model reads of the gated call once it was interrupted.
var gatedUnknown = unknownText(toolapprovals.Record{ToolName: "skill_manage", Brief: gatedBrief})

// visibleReplySuffix opens the instruction answerTurn appends to an interactive answer.
const visibleReplySuffix = "\n\nAlways respond to the user with a visible assistant message"

func ownedCtx() context.Context { return identityctx.WithIdentityID(context.Background(), parkOwner) }

// approvalCommitter is parkCommitter with the record half of a resume, over the in-memory fakes.
// Like PoolResumeCommitter it refuses a claim whose record is not pending before it claims any
// pause, decides the record with the claim, and appends no answer for an accept. It is also the
// runner's ToolApprovalStore, so a cancel reads back the records it decided.
type approvalCommitter struct {
	*parkCommitter
	mu     sync.Mutex
	status map[string]toolapprovals.Status // by pause token; absent is pending
	claims []ResumeClaim
}

func (c *approvalCommitter) recordLocked(token string) (toolapprovals.Record, bool) {
	for _, in := range c.records {
		if in.PauseToken == token {
			status, decided := c.status[token]
			if !decided {
				status = toolapprovals.StatusPending
			}
			return toolapprovals.Record{ID: token, Input: in, Status: status}, true
		}
	}
	return toolapprovals.Record{}, false
}

func (c *approvalCommitter) statusOf(token string) toolapprovals.Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	rec, _ := c.recordLocked(token)
	return rec.Status
}

func (c *approvalCommitter) CommitResume(ctx context.Context, claim ResumeClaim) error {
	return c.CommitResumeBatch(ctx, []ResumeClaim{claim})
}

func (c *approvalCommitter) CommitResumeBatch(ctx context.Context, claims []ResumeClaim) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	answers := make(map[string]askuser.ResumeAnswer, len(claims))
	for _, cl := range claims {
		if cl.toolApproval != nil {
			if rec, ok := c.recordLocked(cl.Token); !ok || rec.Status != toolapprovals.StatusPending {
				return ErrResumeDecisionNotAllowed
			}
		}
		answers[cl.Token] = cl.Answer
	}
	if err := c.pause.MarkResumedBatch(ctx, answers); err != nil {
		return err
	}
	for _, cl := range claims {
		c.claims = append(c.claims, cl)
		if d := cl.toolApproval; d != nil {
			c.status[cl.Token] = d.to
			d.decided, _ = c.recordLocked(cl.Token)
			d.decided.Scope = d.storedScope()
		}
		if cl.appendsAnswer() {
			if err := c.conv.AppendTurn(ctx, cl.Turn); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *approvalCommitter) CommitParkedOutcome(ctx context.Context, recordID string, from, to toolapprovals.Status, _ toolapprovals.CallResult, turn conversations.AppendTurnParams) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if rec, ok := c.recordLocked(recordID); !ok || rec.Status != from {
		return toolapprovals.ErrUnavailable
	}
	c.status[recordID] = to
	return c.conv.AppendTurn(ctx, turn)
}

func (c *approvalCommitter) Open(_ context.Context, _, conversationID string) ([]toolapprovals.Record, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var open []toolapprovals.Record
	for _, in := range c.records {
		rec, _ := c.recordLocked(in.PauseToken)
		if in.ConversationID == conversationID && slices.Contains(
			[]toolapprovals.Status{toolapprovals.StatusPending, toolapprovals.StatusAccepted, toolapprovals.StatusRunning}, rec.Status) {
			open = append(open, rec)
		}
	}
	return open, nil
}

func (*approvalCommitter) Decided(context.Context, string, string, int) ([]toolapprovals.Record, error) {
	return nil, nil
}

func (*approvalCommitter) Transition(context.Context, string, string, toolapprovals.Status, toolapprovals.Status) error {
	return nil
}

func (*approvalCommitter) ResultCommitted(context.Context, string, toolapprovals.Record) (bool, error) {
	return false, nil
}

func (*approvalCommitter) Finish(context.Context, string, string, toolapprovals.CallResult) error {
	return errors.New("not used by the resume path")
}

func (*approvalCommitter) StaleAccepted(context.Context, string, time.Time) ([]toolapprovals.Record, error) {
	return nil, nil
}

func (*approvalCommitter) Running(context.Context, string) ([]toolapprovals.Record, error) {
	return nil, nil
}

func (*approvalCommitter) SetScope(context.Context, string, string, string) error { return nil }

// newApprovalHarness runs a turn over the given calls (G, a gated skill_manage delete, by
// default) that parks at least one, with the record store wired on the committer and the runner.
func newApprovalHarness(t *testing.T, calls ...llm.ToolCall) (*parkHarness, *approvalCommitter) {
	t.Helper()
	if len(calls) == 0 {
		calls = append(calls, agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs))
	}
	h := newParkHarness(t, nil, calls...)
	c := &approvalCommitter{parkCommitter: h.committer, status: map[string]toolapprovals.Status{}}
	h.r.resumeCommitter, h.r.toolApprovals = c, c
	if _, err := drain(h.r.Turn(ownedCtx(), h.convID, new("tidy up"))); err != nil {
		t.Fatalf("turn: %v", err)
	}
	if len(c.records) == 0 {
		t.Fatal("the turn parked no call")
	}
	return h, c
}

// tokenOf is the pause token of the parked call with that id.
func (c *approvalCommitter) tokenOf(t *testing.T, callID string) string {
	t.Helper()
	for _, in := range c.records {
		if in.ToolCallID == callID {
			return in.PauseToken
		}
	}
	t.Fatalf("no record for call %s", callID)
	return ""
}

// optionValue is the stored value of the pause's option whose scope code is scope.
func optionValue(t *testing.T, pause PauseStore, token string, scope gateway.ApprovalScope) string {
	t.Helper()
	return optionValueAs(t, ownedCtx(), pause, token, scope)
}

// optionValueAs is optionValue read as ctx's identity.
func optionValueAs(t *testing.T, ctx context.Context, pause PauseStore, token string, scope gateway.ApprovalScope) string {
	t.Helper()
	pending, err := pause.GetByToken(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	var options []gateway.ScopeOption
	if err := json.Unmarshal(pending.Options, &options); err != nil {
		t.Fatalf("stored options %s: %v", pending.Options, err)
	}
	for _, o := range options {
		if strings.HasPrefix(o.Value, "gateway_scope:"+string(scope)+":") {
			return o.Value
		}
	}
	t.Fatalf("no %s option in %s", scope, pending.Options)
	return ""
}

// toolTurnsFor returns every tool turn that answers callID.
func toolTurnsFor(h *parkHarness, callID string) []conversations.AppendTurnParams {
	var out []conversations.AppendTurnParams
	for _, turn := range h.turns() {
		if turn.Role == llm.RoleTool && turn.ToolCallID == callID {
			out = append(out, turn)
		}
	}
	return out
}

func TestAcceptOfAToolApprovalAppendsNoAnswer(t *testing.T) {
	h, c := newApprovalHarness(t)
	token := c.tokenOf(t, "G")
	directive, err := h.r.SubmitAnswer(ownedCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: optionValue(t, h.pause, token, gateway.ScopeOnce)})
	if err != nil {
		t.Fatalf("SubmitAnswer: %v", err)
	}
	if directive.Outcome != OutcomeContinue {
		t.Fatalf("directive = %+v, want continue", directive)
	}
	if got := toolTurnsFor(h, "G"); len(got) != 0 {
		t.Fatalf("tool turns for G = %+v, want none until the call runs", got)
	}
	if s := c.statusOf(token); s != toolapprovals.StatusAccepted {
		t.Fatalf("record = %s, want accepted", s)
	}
	if n := h.pause.unresolvedCount(h.convID); n != 0 {
		t.Fatalf("unresolved pauses = %d, want the card answered", n)
	}
}

func TestDeclineAnswersOnTheOriginalCall(t *testing.T) {
	for _, tc := range []struct{ said, want string }{
		{"", "The operator declined skill_manage " + gatedBrief + ". Do not retry this call unless the operator asks again."},
		{"wait", "The operator declined skill_manage " + gatedBrief + ". Do not retry this call unless the operator asks again.\nThe operator said: wait"},
	} {
		t.Run("said="+tc.said, func(t *testing.T) {
			h, c := newApprovalHarness(t)
			token := c.tokenOf(t, "G")
			if _, err := h.r.SubmitAnswer(ownedCtx(), token, ResponseInput{Action: askuser.ActionDecline, Content: tc.said}); err != nil {
				t.Fatalf("SubmitAnswer: %v", err)
			}
			got := toolTurnsFor(h, "G")
			if len(got) != 1 {
				t.Fatalf("tool turns for G = %+v, want one", got)
			}
			text, suffix, found := strings.Cut(got[0].Content, visibleReplySuffix)
			if text != tc.want || !found || suffix == "" {
				t.Fatalf("decline answer = %q, want %q and then the visible-reply suffix", got[0].Content, tc.want)
			}
			if s := c.statusOf(token); s != toolapprovals.StatusDeclined {
				t.Fatalf("record = %s, want declined", s)
			}
		})
	}
}

func TestExpiryAnswersExpiredNotRun(t *testing.T) {
	h, c := newApprovalHarness(t)
	token := c.tokenOf(t, "G")
	expired, err := h.r.ExpirePendingApprovals(ownedCtx(), time.Now(), 10)
	if err != nil || expired != 1 {
		t.Fatalf("ExpirePendingApprovals = %d, %v; want 1, nil", expired, err)
	}
	want := "The approval for skill_manage " + gatedBrief + " expired before the operator decided; it was not run. Do not retry it unless the operator asks."
	if got := toolTurnsFor(h, "G"); len(got) != 1 || got[0].Content != want {
		t.Fatalf("tool turns for G = %+v, want exactly %q", got, want)
	}
	if s := c.statusOf(token); s != toolapprovals.StatusExpired {
		t.Fatalf("record = %s, want expired", s)
	}
}

func TestScopeFromTheStoredOptions(t *testing.T) {
	h, c := newApprovalHarness(t)
	token := c.tokenOf(t, "G")
	pending, err := h.pause.GetByToken(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	foreign := strings.Replace(optionValue(t, h.pause, token, gateway.ScopeAlways), "skill_manage delete", "task cancel", 1)
	for answer, want := range map[string]gateway.ApprovalScope{
		optionValue(t, h.pause, token, gateway.ScopeOnce):    gateway.ScopeOnce,
		optionValue(t, h.pause, token, gateway.ScopeSession): gateway.ScopeSession,
		optionValue(t, h.pause, token, gateway.ScopeAlways):  gateway.ScopeAlways,
		foreign: gateway.ScopeOnce,
		"yes":   gateway.ScopeOnce,
	} {
		claim, err := h.r.operatorResumeClaim(ownedCtx(), token, pending, ResponseInput{Action: askuser.ActionAccept, Content: answer})
		if err != nil {
			t.Fatalf("operatorResumeClaim(%q): %v", answer, err)
		}
		if claim.toolApproval == nil || claim.toolApproval.to != toolapprovals.StatusAccepted || claim.toolApproval.scope != want {
			t.Fatalf("decision for %q = %+v, want accepted with scope %s", answer, claim.toolApproval, want)
		}
	}
	if _, err := h.r.SubmitAnswer(ownedCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: optionValue(t, h.pause, token, gateway.ScopeSession)}); err != nil {
		t.Fatalf("SubmitAnswer: %v", err)
	}
	if got := c.claims[len(c.claims)-1].toolApproval; got.scope != gateway.ScopeSession || got.decided.Scope != string(gateway.ScopeOnce) {
		t.Fatalf("committed decision = %+v, want the session scope chosen and once stored until the widen", got)
	}
}

// holdThread takes the conversation's thread lock as a live park round holds it.
func holdThread(t *testing.T, h *parkHarness) {
	t.Helper()
	unlock, ok := h.r.TryLockThread(ownedCtx(), h.convID)
	if !ok {
		t.Fatal("thread lock already held")
	}
	t.Cleanup(unlock)
}

func TestResolveWhileTheParkRoundRunsIsBusy(t *testing.T) {
	h, c := newApprovalHarness(t)
	token := c.tokenOf(t, "G")
	holdThread(t, h)
	accept := ResponseInput{Action: askuser.ActionAccept, Content: optionValue(t, h.pause, token, gateway.ScopeOnce)}
	if _, err := h.r.SubmitAnswer(ownedCtx(), token, accept); !errors.Is(err, ErrThreadBusy) {
		t.Fatalf("SubmitAnswer = %v, want ErrThreadBusy", err)
	}
	if _, err := h.r.SubmitAnswers(ownedCtx(), map[string]ResponseInput{token: accept}); !errors.Is(err, ErrThreadBusy) {
		t.Fatalf("SubmitAnswers = %v, want ErrThreadBusy", err)
	}
	if n := h.pause.unresolvedCount(h.convID); n != 1 || c.statusOf(token) != toolapprovals.StatusPending || len(c.claims) != 0 {
		t.Fatalf("unresolved = %d, record = %s, claims = %d; want the card and its record untouched", n, c.statusOf(token), len(c.claims))
	}
}

func TestHostReviewResolveWhileTheParkRoundRunsIsBusy(t *testing.T) {
	h, c := newApprovalHarness(t)
	token := newConvID(t)
	if err := h.pause.Insert(context.Background(), askuser.InsertParams{
		Token: token, ConversationID: h.convID, Kind: "approval", Question: "Approve the task?", ToolCallID: "T",
		ResumeContext: json.RawMessage(`{"type":"scheduled_task_approval","task_id":"` + newConvID(t) + `","allowed_decisions":["accept","decline","cancel"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	holdThread(t, h)
	accept := ResponseInput{Action: askuser.ActionAccept, Content: "yes"}
	if _, err := h.r.SubmitAnswer(ownedCtx(), token, accept); !errors.Is(err, ErrThreadBusy) {
		t.Fatalf("SubmitAnswer = %v, want ErrThreadBusy", err)
	}
	if _, err := h.r.SubmitAnswers(ownedCtx(), map[string]ResponseInput{token: accept}); !errors.Is(err, ErrThreadBusy) {
		t.Fatalf("SubmitAnswers = %v, want ErrThreadBusy", err)
	}
	if n := h.pause.unresolvedCount(h.convID); n != 2 || len(c.claims) != 0 {
		t.Fatalf("unresolved = %d, claims = %d; want no claim to reach the task row", n, len(c.claims))
	}
}

func TestCancelWhileTheParkRoundRunsIsBusy(t *testing.T) {
	h, c := newApprovalHarness(t)
	token := c.tokenOf(t, "G")
	before := len(h.turns())
	holdThread(t, h)
	if _, err := h.r.SubmitAnswer(ownedCtx(), token, ResponseInput{Action: askuser.ActionCancel}); !errors.Is(err, ErrThreadBusy) {
		t.Fatalf("SubmitAnswer(cancel) = %v, want ErrThreadBusy", err)
	}
	if n := h.pause.unresolvedCount(h.convID); n != 1 || c.statusOf(token) != toolapprovals.StatusPending || len(h.turns()) != before {
		t.Fatalf("unresolved = %d, record = %s, turns %d -> %d; want nothing changed", n, c.statusOf(token), before, len(h.turns()))
	}
}

// insertAskUserPause adds a free ask_user approval to the harness's conversation.
func insertAskUserPause(t *testing.T, h *parkHarness) string {
	t.Helper()
	token := newConvID(t)
	if err := h.pause.Insert(context.Background(), askuser.InsertParams{
		Token: token, ConversationID: h.convID, Kind: "approval", Question: "Go ahead?", ToolCallID: "Q",
		ResumeContext: json.RawMessage(`{"allowed_decisions":["accept","decline","cancel"]}`),
	}); err != nil {
		t.Fatal(err)
	}
	return token
}

func TestAskUserResolveTakesNoLock(t *testing.T) {
	h, _ := newApprovalHarness(t)
	token := insertAskUserPause(t, h)
	holdThread(t, h)
	if _, err := h.r.SubmitAnswer(ownedCtx(), token, ResponseInput{Action: askuser.ActionAccept, Content: "yes"}); err != nil {
		t.Fatalf("SubmitAnswer of a plain ask_user with the lock held elsewhere: %v", err)
	}
	if got := toolTurnsFor(h, "Q"); len(got) != 1 {
		t.Fatalf("tool turns for Q = %+v, want its answer", got)
	}
}

func TestResolveUnderAHeldLockProceeds(t *testing.T) {
	h, c := newApprovalHarness(t)
	token := c.tokenOf(t, "G")
	holdThread(t, h)
	accept := ResponseInput{Action: askuser.ActionAccept, Content: optionValue(t, h.pause, token, gateway.ScopeOnce)}
	if _, err := h.r.SubmitAnswer(WithThreadLockHeld(ownedCtx()), token, accept); err != nil {
		t.Fatalf("SubmitAnswer under the caller's lock: %v", err)
	}
	if s := c.statusOf(token); s != toolapprovals.StatusAccepted {
		t.Fatalf("record = %s, want accepted", s)
	}
}

func TestToolApprovalClaimWithoutTheStoreFails(t *testing.T) {
	h := newParkHarness(t, nil, agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs))
	if _, err := drain(h.r.Turn(ownedCtx(), h.convID, new("tidy up"))); err != nil {
		t.Fatalf("turn: %v", err)
	}
	token := h.pause.lastInsert.Token
	pending, err := h.pause.GetByToken(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	before := len(h.turns())
	for _, action := range []string{askuser.ActionAccept, askuser.ActionDecline} {
		claim := h.r.resumeClaim(token, pending, ResponseInput{Action: action, Content: "yes"})
		// The pool committer refuses before it opens a transaction: its nil pool is never touched.
		for name, committer := range map[string]ResumeCommitter{
			"split": newSplitResumeCommitter(h.conv, h.pause),
			"pool":  NewPoolResumeCommitter(nil, nil, nil),
		} {
			if err := committer.CommitResume(ownedCtx(), claim); !errors.Is(err, errToolApprovalsNotWired) {
				t.Fatalf("%s CommitResume(%s) = %v, want errToolApprovalsNotWired", name, action, err)
			}
			if err := committer.CommitResumeBatch(ownedCtx(), []ResumeClaim{claim}); !errors.Is(err, errToolApprovalsNotWired) {
				t.Fatalf("%s CommitResumeBatch(%s) = %v, want errToolApprovalsNotWired", name, action, err)
			}
		}
	}
	if n := h.pause.unresolvedCount(h.convID); n != 1 || len(h.turns()) != before {
		t.Fatalf("unresolved = %d, turns %d -> %d; want nothing committed", n, before, len(h.turns()))
	}
}

func TestResumeClaimCarriesTheDecisionWhateverTheWiring(t *testing.T) {
	h, c := newApprovalHarness(t)
	token := c.tokenOf(t, "G")
	pending, err := h.pause.GetByToken(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	accept := ResponseInput{Action: askuser.ActionAccept, Content: "yes"}
	for name, store := range map[string]ToolApprovalStore{"with the store": c, "without the store": nil} {
		h.r.toolApprovals = store
		if d := h.r.resumeClaim(token, pending, accept).toolApproval; d == nil || d.to != toolapprovals.StatusAccepted {
			t.Fatalf("%s: decision = %+v, want accepted", name, d)
		}
	}
	plain, err := h.pause.GetByToken(context.Background(), insertAskUserPause(t, h))
	if err != nil {
		t.Fatal(err)
	}
	if d := h.r.resumeClaim(plain.Token, plain, accept).toolApproval; d != nil {
		t.Fatalf("an ask_user claim carries a decision %+v", d)
	}
}

// cancelledAnswerOf reports whether the pause was answered by the parked turn's close, which
// claims it with the cancelled text, rather than by a bulk resolve after it.
func cancelledAnswerOf(h *parkHarness, token string) bool {
	h.pause.mu.Lock()
	defer h.pause.mu.Unlock()
	answer := h.pause.answers[token]
	return answer.Action == askuser.ActionExpired &&
		answer.Content == "The request was cancelled before skill_manage "+gatedBrief+" ran; it was not run."
}

func TestConversationDeleteClosesTheParkedTurnFirst(t *testing.T) {
	h, c := newApprovalHarness(t)
	token := c.tokenOf(t, "G")
	affected, err := h.r.DeleteConversationLifecycle(ownedCtx(), parkOwner, h.convID)
	if err != nil || affected != 1 {
		t.Fatalf("DeleteConversationLifecycle = %d, %v; want 1, nil", affected, err)
	}
	if s := c.statusOf(token); s != toolapprovals.StatusCancelled || !cancelledAnswerOf(h, token) {
		t.Fatalf("record = %s, answer = %+v; want the parked turn closed as cancelled before the bulk resolve", s, h.pause.answers[token])
	}
}

func TestStopClosesTheParkedTurnFirst(t *testing.T) {
	h, c := newApprovalHarness(t)
	token := c.tokenOf(t, "G")
	if err := h.r.Stop(ownedCtx(), h.convID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if s := c.statusOf(token); s != toolapprovals.StatusCancelled || !cancelledAnswerOf(h, token) {
		t.Fatalf("record = %s, answer = %+v; want the parked turn closed as cancelled", s, h.pause.answers[token])
	}
	if got := toolTurnsFor(h, "G"); len(got) != 1 {
		t.Fatalf("tool turns for G = %+v, want only the close's answer", got)
	}
}

// closeParkedTurn settles a pending record through its pause and an accepted one through its
// record, each with the text of the state it ends in, and refuses a state neither can reach.
func TestCloseParkedTurnSettlesWhatHasNotRun(t *testing.T) {
	h, c := newApprovalHarness(t,
		agenttest.MakeToolCall("G1", "skill_manage", gatedDeleteArgs),
		agenttest.MakeToolCall("G2", "skill_manage", `{"action":"delete","name":"other-skill"}`),
	)
	first := c.tokenOf(t, "G1")
	if _, err := h.r.SubmitAnswer(ownedCtx(), first, ResponseInput{Action: askuser.ActionAccept, Content: optionValue(t, h.pause, first, gateway.ScopeOnce)}); err != nil {
		t.Fatalf("accept G1: %v", err)
	}
	records, err := c.Open(ownedCtx(), parkOwner, h.convID)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.r.closeParkedTurn(ownedCtx(), h.convID, records, toolapprovals.StatusDeclined); err == nil {
		t.Fatal("closeParkedTurn accepted declined, which an accepted record cannot reach")
	}
	if err := h.r.closeParkedTurn(ownedCtx(), h.convID, records, toolapprovals.StatusNotRun); err != nil {
		t.Fatalf("closeParkedTurn: %v", err)
	}
	for call, name := range map[string]string{"G1": "obsolete-skill", "G2": "other-skill"} {
		got := toolTurnsFor(h, call)
		if len(got) != 1 || !strings.HasPrefix(got[0].Content, "skill_manage (args: action: delete; name: "+name+") was not run: the conversation moved on") {
			t.Fatalf("tool turns for %s = %+v, want one not-run answer", call, got)
		}
		if s := c.statusOf(c.tokenOf(t, call)); s != toolapprovals.StatusNotRun {
			t.Fatalf("record of %s = %s, want not_run", call, s)
		}
	}
}

func TestCommitPauseRefusesRecordsWithoutPauses(t *testing.T) {
	conv, pause := newFakeConvStore(), newFakePauseStore()
	convID := newConvID(t)
	turn := conversations.AppendTurnParams{ConversationID: convID, Role: llm.RoleAssistant, ToolCalls: []byte(`[{"id":"G"}]`)}
	records := []toolapprovals.Input{{ConversationID: convID, PauseToken: newConvID(t), ToolCallID: "G"}}
	wired := NewPoolResumeCommitter(nil, nil, nil)
	wired.SetToolApprovals(toolapprovals.NewStore(nil))
	for name, c := range map[string]ResumeCommitter{"split": newSplitResumeCommitter(conv, pause), "pool": wired} {
		if err := c.CommitPause(context.Background(), turn, nil, records); !errors.Is(err, errRecordsWithoutPauses) {
			t.Fatalf("%s CommitPause = %v, want errRecordsWithoutPauses", name, err)
		}
	}
	if pause.inserts != 0 || len(conv.turns[convID]) != 0 {
		t.Fatalf("pause inserts = %d, turns = %d, want nothing written", pause.inserts, len(conv.turns[convID]))
	}
}

// T3-I1: W, held behind the parked G in a write batch, was answered with its synthetic "not run"
// result in the park round. It has no record and no pause, so no way G ends answers it again.
func TestHeldCallIsAnsweredOnceWhateverEndsItsParkedCall(t *testing.T) {
	for name, end := range map[string]func(t *testing.T, h *parkHarness, token string){
		"decline": func(t *testing.T, h *parkHarness, token string) {
			if _, err := h.r.SubmitAnswer(ownedCtx(), token, ResponseInput{Action: askuser.ActionDecline}); err != nil {
				t.Fatalf("decline: %v", err)
			}
		},
		"expiry": func(t *testing.T, h *parkHarness, _ string) {
			if n, err := h.r.ExpirePendingApprovals(ownedCtx(), time.Now(), 10); err != nil || n != 1 {
				t.Fatalf("expiry = %d, %v; want G expired", n, err)
			}
		},
		"cancel": func(t *testing.T, h *parkHarness, token string) {
			if _, err := h.r.SubmitAnswer(ownedCtx(), token, ResponseInput{Action: askuser.ActionCancel}); err != nil {
				t.Fatalf("cancel: %v", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, c := newApprovalHarness(t,
				agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs),
				agenttest.MakeToolCall("W", "notes_write", `{"note":"x"}`),
			)
			end(t, h, c.tokenOf(t, "G"))
			if got := toolTurnsFor(h, "W"); len(got) != 1 || !strings.HasPrefix(got[0].Content, "Not run:") {
				t.Fatalf("tool turns for W = %+v, want only its synthetic result", got)
			}
			if got := toolTurnsFor(h, "G"); len(got) != 1 {
				t.Fatalf("tool turns for G = %+v, want one answer", got)
			}
		})
	}
}
