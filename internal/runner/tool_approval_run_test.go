package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// closingCommitter is openCommitter that also closes a pending record with its pause, as the
// pool committer does in one resume transaction: a record another writer decided first leaves
// the claim to fail on its pause.
type closingCommitter struct {
	*openCommitter
	pause  *fakePauseStore
	claims []ResumeClaim
}

func (c *closingCommitter) CommitResume(ctx context.Context, claim ResumeClaim) error {
	if claim.toolApproval == nil {
		return c.openCommitter.CommitResume(ctx, claim)
	}
	err := c.records.Transition(ctx, "", claim.Token, toolapprovals.StatusPending, claim.toolApproval.to)
	if err != nil && !errors.Is(err, toolapprovals.ErrUnavailable) {
		return err
	}
	if err := c.pause.MarkResumed(ctx, claim.Token, claim.Answer); err != nil {
		return err
	}
	if err != nil {
		return errNoOpenRecord
	}
	c.claims = append(c.claims, claim)
	return c.conv.AppendTurn(ctx, claim.Turn)
}

func newClosingHarness(t *testing.T) (*openHarness, *closingCommitter) {
	t.Helper()
	h := newOpenHarness(t)
	c := &closingCommitter{openCommitter: h.r.resumeCommitter.(*openCommitter), pause: h.pause}
	h.r.resumeCommitter = c
	return h, c
}

// committedRecords is the record store whose ResultCommitted answers committed, or fails.
type committedRecords struct {
	*recordStore
	committed bool
	err       error
}

func (s committedRecords) ResultCommitted(context.Context, string, toolapprovals.Record) (bool, error) {
	return s.committed, s.err
}

// failingAfter is a path reader whose reads fail after the first ok ones.
type failingAfter struct {
	paths PathReader
	ok    int
}

func (p *failingAfter) PathAfter(ctx context.Context, convID string, leaf, anchor int) (conversations.PathTurn, []conversations.PathTurn, bool, error) {
	if p.ok == 0 {
		return conversations.PathTurn{}, nil, false, errRead
	}
	p.ok--
	return p.paths.PathAfter(ctx, convID, leaf, anchor)
}

func notRunText(t *testing.T) string {
	t.Helper()
	text, err := settledText(toolapprovals.StatusNotRun, "skill_manage", gatedBrief)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// lastTurn is the conversation's last turn.
func (h *openHarness) lastTurn() conversations.AppendTurnParams {
	h.conv.mu.Lock()
	defer h.conv.mu.Unlock()
	turns := h.conv.turns[h.convID]
	return turns[len(turns)-1]
}

func (h *openHarness) turnCount() int {
	h.conv.mu.Lock()
	defer h.conv.mu.Unlock()
	return len(h.conv.turns[h.convID])
}

func TestAReadyPlanCarriesEachAcceptedRecordInOrder(t *testing.T) {
	plan := parkedTurnPlan{outcome: parkedTurnReady, run: []toolapprovals.Record{
		{ID: "r1", ConversationID: "c", ToolCallID: "G1", ToolName: "skill_manage", AssistantSeq: 2,
			ExecuteArgs: json.RawMessage(`{"a":1}`), Fingerprint: "f1", Brief: "b1", OperatorID: "op", Scope: "session"},
		{ID: "r2", ConversationID: "c", ToolCallID: "G2", ToolName: "board", AssistantSeq: 2},
	}}
	calls := plan.approvedCalls()
	if len(calls) != 2 || calls[0].ToolCallID != "G1" || calls[1].ToolCallID != "G2" {
		t.Fatalf("approved calls = %+v, want G1 then G2", calls)
	}
	first := calls[0]
	if first.ConversationID != "c" || first.ToolName != "skill_manage" || string(first.Arguments) != `{"a":1}` ||
		first.Fingerprint != "f1" || first.OperatorID != "op" || first.Scope != "session" || first.Brief != "b1" {
		t.Fatalf("first approved call = %+v, want every field of its record", first)
	}
	open := plan.openCalls()
	if _, ok := open[conversations.OpenCall{AssistantSeq: 2, ToolCallID: "G2"}]; !ok || len(open) != 2 {
		t.Fatalf("open calls = %v, want both calls of turn 2", open)
	}
	if persisted := plan.persistedCalls(); len(persisted) != 2 || persisted["G1"].recordID != "r1" || persisted["G2"].recordID != "r2" {
		t.Fatalf("persisted calls = %+v, want each call with its record", persisted)
	}
	none := parkedTurnPlan{}
	if none.openCalls() != nil || none.persistedCalls() != nil || len(none.approvedCalls()) != 0 {
		t.Fatal("an empty plan carries calls")
	}
}

func TestPrepareParkedTurnRunsOnlyAReadyTail(t *testing.T) {
	record := conversations.AppendTurnParams{Role: llm.RoleAssistant, Content: "A scheduled run finished."}
	ownResult := conversations.AppendTurnParams{Role: llm.RoleTool, ToolCallID: "A", Content: "an answer"}
	laterRound := conversations.AppendTurnParams{Role: llm.RoleAssistant, ToolCalls: []byte(`[{"id":"later","type":"function","function":{"name":"read_notes","arguments":"{}"}}]`)}
	cases := map[string]struct {
		status  toolapprovals.Status
		after   []conversations.AppendTurnParams
		leaf    int
		outcome parkedTurnOutcome
		holds   int
	}{
		"a card to decide":            {status: toolapprovals.StatusPending, outcome: parkedTurnNotReady, holds: 1},
		"ready, the path's tail":      {status: toolapprovals.StatusAccepted, outcome: parkedTurnReady},
		"ready, a record after":       {status: toolapprovals.StatusAccepted, after: []conversations.AppendTurnParams{record}, outcome: parkedTurnReady},
		"ready, records and a result": {status: toolapprovals.StatusAccepted, after: []conversations.AppendTurnParams{record, ownResult, record}, outcome: parkedTurnReady},
		"ready, a round after":        {status: toolapprovals.StatusAccepted, after: []conversations.AppendTurnParams{record, laterRound}, outcome: parkedTurnNotReady, holds: 1},
		"ready, a message after":      {status: toolapprovals.StatusAccepted, after: []conversations.AppendTurnParams{record, {Role: llm.RoleUser, Content: "later"}}, outcome: parkedTurnNotReady, holds: 1},
		"ready, a system turn after":  {status: toolapprovals.StatusAccepted, after: []conversations.AppendTurnParams{{Role: llm.RoleSystem, Content: "later"}}, outcome: parkedTurnNotReady, holds: 1},
		"ready, a stray result after": {status: toolapprovals.StatusAccepted, after: []conversations.AppendTurnParams{{Role: llm.RoleTool, ToolCallID: "other", Content: "later"}}, outcome: parkedTurnNotReady, holds: 1},
		"a card to decide, a record":  {status: toolapprovals.StatusPending, after: []conversations.AppendTurnParams{record}, outcome: parkedTurnNotReady, holds: 1},
		"a path short of the turn":    {status: toolapprovals.StatusAccepted, leaf: 1},
		"a path reaching the turn":    {status: toolapprovals.StatusAccepted, leaf: 3, outcome: parkedTurnReady},
		"a pending card, short path":  {status: toolapprovals.StatusPending, leaf: 1},
		"a pending card, its results": {status: toolapprovals.StatusPending, leaf: 3, outcome: parkedTurnNotReady, holds: 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			steers := &countingSteers{}
			h.r.steerHold = steers
			h.record("rec-1", "G", tc.status, time.Now())
			for _, turn := range tc.after {
				h.appendTurn(t, turn)
			}
			_, plan, err := h.r.prepareParkedTurn(ownedCtx(), h.convID, turnInput{branchLeaf: tc.leaf})
			if err != nil || plan.outcome != tc.outcome || steers.holds != tc.holds {
				t.Fatalf("plan %+v, holds %d, err %v; want outcome %d with %d holds", plan, steers.holds, err, tc.outcome, tc.holds)
			}
			if wantRun := tc.outcome == parkedTurnReady; wantRun != (len(plan.run) == 1 && plan.run[0].ID == "rec-1") {
				t.Fatalf("plan runs %+v; want rec-1 only when ready", plan.run)
			}
		})
	}
}

func TestPrepareParkedTurnReportsItsReadAndHoldFailures(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	// With nothing to settle, settleParkedTurn reads the path once; the plan's own read is the second.
	h.r.paths = &failingAfter{paths: h.paths, ok: 1}
	if _, _, err := h.r.prepareParkedTurn(ownedCtx(), h.convID, turnInput{}); !errors.Is(err, errRead) {
		t.Fatalf("path read fails: err = %v, want it", err)
	}

	h.r.paths = h.paths
	h.r.steerHold = &countingSteers{holdErr: errRead}
	h.record("rec-2", "G2", toolapprovals.StatusPending, time.Time{})
	if _, plan, err := h.r.prepareParkedTurn(ownedCtx(), h.convID, turnInput{}); !errors.Is(err, errRead) || plan.outcome != 0 {
		t.Fatalf("hold fails: plan %+v, err %v; want no plan and the hold's error", plan, err)
	}

	h.r.paths = failingPaths{}
	if _, _, err := h.r.prepareParkedTurn(ownedCtx(), h.convID, turnInput{}); !errors.Is(err, errRead) {
		t.Fatalf("settle fails: err = %v, want it", err)
	}
}

// D21: the window counts from the last decision and is inclusive.
func TestAnAcceptedCallPastItsWindowClosesAsNotRun(t *testing.T) {
	decided := time.Now().Add(-time.Hour)
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, decided)
	state, _, err := h.r.openParkedTurn(ownedCtx(), h.convID)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := h.r.closeLapsedAccepted(ownedCtx(), h.convID, state, decided.Add(acceptedRunWindow)); err != nil || n != 0 {
		t.Fatalf("at the window's end: closed %d, %v; want none", n, err)
	}
	before := h.turnCount()
	if n, err := h.r.closeLapsedAccepted(ownedCtx(), h.convID, state, decided.Add(acceptedRunWindow+time.Nanosecond)); err != nil || n != 1 {
		t.Fatalf("past the window: closed %d, %v; want one", n, err)
	}
	if h.records.status("rec-1") != toolapprovals.StatusNotRun || h.turnCount() != before+1 || h.lastTurn().Content != notRunText(t) {
		t.Fatalf("record %s, last turn %+v; want not_run answered once", h.records.status("rec-1"), h.lastTurn())
	}

	h = newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, decided)
	h.record("rec-2", "G2", toolapprovals.StatusPending, time.Time{})
	state, _, _ = h.r.openParkedTurn(ownedCtx(), h.convID)
	if n, err := h.r.closeLapsedAccepted(ownedCtx(), h.convID, state, time.Now()); err != nil || n != 0 {
		t.Fatalf("a card still pending: closed %d, %v; want no window running", n, err)
	}
}

func TestClosingAParkedTurnAnswersEachCallThatHasNotRun(t *testing.T) {
	h, c := newClosingHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusPending, time.Time{})
	h.pendingCard(t, "rec-1", "G")
	if err := h.r.closeParkedTurn(ownedCtx(), h.convID, h.records.list(func(toolapprovals.Record) bool { return true }), toolapprovals.StatusNotRun); err != nil {
		t.Fatal(err)
	}
	if len(c.claims) != 1 || c.claims[0].Answer.Action != askuser.ActionExpired || c.claims[0].Turn.ToolCallID != "G" {
		t.Fatalf("claims = %+v, want one expired claim answering G", c.claims)
	}
	if h.records.status("rec-1") != toolapprovals.StatusNotRun || h.lastTurn().Content != notRunText(t) {
		t.Fatalf("record %s, last turn %+v; want not_run with its text", h.records.status("rec-1"), h.lastTurn())
	}

	// An accepted record whose Start won the race is left to its own result.
	h = newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusRunning, time.Now())
	raced := h.records.list(func(toolapprovals.Record) bool { return true })
	raced[0].Status = toolapprovals.StatusAccepted
	before := h.turnCount()
	if err := h.r.closeParkedTurn(ownedCtx(), h.convID, raced, toolapprovals.StatusNotRun); err != nil {
		t.Fatalf("a raced accept: %v", err)
	}
	if h.records.status("rec-1") != toolapprovals.StatusRunning || h.turnCount() != before {
		t.Fatalf("a raced accept was answered: record %s, turns %d -> %d", h.records.status("rec-1"), before, h.turnCount())
	}

	// The open committer cannot close a pending record: its error names the call.
	h = newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusPending, time.Time{})
	if err := h.r.closeParkedTurn(ownedCtx(), h.convID, h.records.list(func(toolapprovals.Record) bool { return true }), toolapprovals.StatusCancelled); !errors.Is(err, errToolApprovalsNotWired) {
		t.Fatalf("a failed close: err = %v, want the committer's error", err)
	}
	before = h.turnCount()
	err := h.r.closeParkedTurn(ownedCtx(), h.convID, h.records.list(func(toolapprovals.Record) bool { return true }), toolapprovals.StatusDone)
	if err == nil || !strings.Contains(err.Error(), "close a parked turn as done: not a state a call that has not run ends in") {
		t.Fatalf("closing as done = %v, want the refusal of a state a call that has not run never ends in", err)
	}
	if h.records.status("rec-1") != toolapprovals.StatusPending || h.turnCount() != before {
		t.Fatalf("record %s, turns %d -> %d; want nothing closed or answered", h.records.status("rec-1"), before, h.turnCount())
	}
}

// Nothing runs a running record's call any more, so it ends unknown: the result and the record move
// in one transaction, and the only answer a running record can have is that the call went to the
// background. Such a call gets no second answer.
func TestRecoveryAnswersARunningCallOnce(t *testing.T) {
	cases := map[string]struct {
		committed, resultOnPath, answered bool
	}{
		"an answer on the path":       {committed: true, resultOnPath: true},
		"an answer off the path":      {committed: true, answered: true},
		"no answer":                   {answered: true},
		"a reply the store never had": {resultOnPath: true, answered: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			h.record("rec-1", "G", toolapprovals.StatusRunning, time.Now())
			h.r.toolApprovals = committedRecords{recordStore: h.records, committed: tc.committed}
			if tc.resultOnPath {
				h.appendTurn(t, conversations.AppendTurnParams{Role: llm.RoleTool, ToolCallID: "G", Content: "in progress"})
			}
			before := h.turnCount()
			if _, _, err := h.r.settleParkedTurn(ownedCtx(), h.convID, 0, time.Now()); err != nil {
				t.Fatal(err)
			}
			if got := h.records.status("rec-1"); got != toolapprovals.StatusUnknown || (h.turnCount() > before) != tc.answered {
				t.Fatalf("record = %s, turns %d -> %d; want unknown, answered %v", got, before, h.turnCount(), tc.answered)
			}
		})
	}
}

func TestRecoveryReportsItsFailures(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusRunning, time.Now())
	h.r.toolApprovals = committedRecords{recordStore: h.records, err: errRead}
	if _, _, err := h.r.settleParkedTurn(ownedCtx(), h.convID, 0, time.Now()); !errors.Is(err, errRead) {
		t.Fatalf("result read fails: err = %v, want it", err)
	}

	// openParkedTurnOn reads the path once; the recovery's own read is the second.
	h.r.toolApprovals = h.records
	h.r.paths = &failingAfter{paths: h.paths, ok: 1}
	if _, _, err := h.r.settleParkedTurn(ownedCtx(), h.convID, 0, time.Now()); !errors.Is(err, errRead) {
		t.Fatalf("path read fails: err = %v, want it", err)
	}

	h.r.paths = h.paths
	h.r.resumeCommitter = h.r.resumeCommitter.(*openCommitter).splitResumeCommitter
	if _, _, err := h.r.settleParkedTurn(ownedCtx(), h.convID, 0, time.Now()); !errors.Is(err, errToolApprovalsNotWired) {
		t.Fatalf("the unknown answer fails: err = %v, want it", err)
	}
}

// D4.3: a message closes the parked turn's calls as not_run before its user turn lands, and a
// branch leaf at the head follows the answers.
func TestAMessageClosesTheParkedTurnAndItsLeafFollows(t *testing.T) {
	msg := "something else"
	for name, tc := range map[string]struct{ leaf, wantLeaf int }{
		"no leaf":           {},
		"leaf at the head":  {leaf: 3, wantLeaf: 4},
		"leaf off the head": {leaf: 2, wantLeaf: 2},
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
			ctx, plan, err := h.r.prepareParkedTurn(WithBranchLeaf(ownedCtx(), tc.leaf), h.convID, turnInput{visibleUserMsg: &msg})
			if err != nil || plan.outcome != 0 {
				t.Fatalf("plan %+v, err %v; want none", plan, err)
			}
			if h.records.status("rec-1") != toolapprovals.StatusNotRun || h.lastTurn().Content != notRunText(t) {
				t.Fatalf("record %s, last turn %+v; want not_run answered", h.records.status("rec-1"), h.lastTurn())
			}
			if got := branchLeaf(ctx); got != tc.wantLeaf {
				t.Fatalf("branch leaf = %d, want %d", got, tc.wantLeaf)
			}
		})
	}

	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	h.r.toolApprovals = failingRecords{recordStore: h.records, openErr: errRead}
	if _, _, err := h.r.prepareParkedTurn(ownedCtx(), h.convID, turnInput{visibleUserMsg: &msg}); !errors.Is(err, errRead) {
		t.Fatalf("records unreadable: err = %v, want it", err)
	}
}

func TestAnEditClosesTheParkedTurnFirst(t *testing.T) {
	h := newOpenHarness(t)
	h.r.toolApprovals = nil
	if err := h.r.CloseParkedTurnForEdit(ownedCtx(), "any", 1); err != nil {
		t.Fatalf("without the store: %v", err)
	}

	h = newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	if err := h.r.CloseParkedTurnForEdit(context.Background(), "no-such-conversation", 1); err == nil {
		t.Fatal("an edit of an unknown conversation closed nothing and said nothing")
	}
	h.r.paths = failingPaths{}
	if err := h.r.CloseParkedTurnForEdit(ownedCtx(), h.convID, 1); !errors.Is(err, errRead) || h.records.status("rec-1") != toolapprovals.StatusAccepted {
		t.Fatalf("an edit that cannot read its turn: err %v, record %s; want the error and the card open", err, h.records.status("rec-1"))
	}
	h.r.paths = h.paths
	if err := h.r.CloseParkedTurnForEdit(ownedCtx(), h.convID, 1); err != nil || h.records.status("rec-1") != toolapprovals.StatusNotRun {
		t.Fatalf("an edit: err %v, record %s; want not_run", err, h.records.status("rec-1"))
	}
}

func TestTheSweepClosesOnlyLapsedAcceptedCalls(t *testing.T) {
	h := newOpenHarness(t)
	h.record("lapsed", "G", toolapprovals.StatusAccepted, time.Now().Add(-time.Hour))
	if n, err := h.r.settleStaleRecords(ownedCtx(), time.Now()); err != nil || n != 1 || h.records.status("lapsed") != toolapprovals.StatusNotRun {
		t.Fatalf("closed %d, %v, record %s; want the lapsed call not_run", n, err, h.records.status("lapsed"))
	}

	h = newOpenHarness(t)
	h.record("fresh", "G", toolapprovals.StatusAccepted, time.Now())
	if n, err := h.r.settleStaleRecords(ownedCtx(), time.Now()); err != nil || n != 0 {
		t.Fatalf("a fresh accept: closed %d, %v; want none", n, err)
	}

	// A conversation that cannot be read is left as it was; the sweep goes on.
	h = newOpenHarness(t)
	h.record("lapsed", "G", toolapprovals.StatusAccepted, time.Now().Add(-time.Hour))
	h.r.paths = failingPaths{}
	if n, err := h.r.settleStaleRecords(ownedCtx(), time.Now()); err != nil || n != 0 || h.records.status("lapsed") != toolapprovals.StatusAccepted {
		t.Fatalf("an unreadable conversation: closed %d, %v; want it left", n, err)
	}

	h.r.paths = h.paths
	h.r.toolApprovals = failingStale{h.records}
	if _, err := h.r.settleStaleRecords(ownedCtx(), time.Now()); !errors.Is(err, errRead) {
		t.Fatalf("stale read fails: err = %v, want it", err)
	}
	h.r.toolApprovals = failingRunning{h.records}
	if _, err := h.r.settleStaleRecords(ownedCtx(), time.Now()); !errors.Is(err, errRead) {
		t.Fatalf("running read fails: err = %v, want it", err)
	}
	h.r.toolApprovals = h.records
	if n, err := h.r.settleStaleRecords(context.Background(), time.Now()); err != nil || n != 0 || h.records.status("lapsed") != toolapprovals.StatusAccepted {
		t.Fatalf("without an identity: closed %d, %v; want nothing", n, err)
	}
}

// A running record whose conversation runs no turn was left by a crash or a killed process: the
// sweep answers it as unknown, and nothing runs it again (D4.1). A turn that holds the lock is
// live and settles its own records.
func TestTheSweepRecoversARunningCallOnlyWhileNoTurnRuns(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusRunning, time.Now())
	unlock, ok := h.r.TryLockThread(ownedCtx(), h.convID)
	if !ok {
		t.Fatal("precondition: the thread lock is free")
	}
	if n, err := h.r.settleStaleRecords(ownedCtx(), time.Now()); err != nil || n != 0 || h.records.status("rec-1") != toolapprovals.StatusRunning {
		t.Fatalf("while a turn holds the lock: closed %d, %v, record %s; want it left running", n, err, h.records.status("rec-1"))
	}
	unlock()
	if n, err := h.r.settleStaleRecords(ownedCtx(), time.Now()); err != nil || n != 1 || h.records.status("rec-1") != toolapprovals.StatusUnknown {
		t.Fatalf("with no turn: closed %d, %v, record %s; want it unknown", n, err, h.records.status("rec-1"))
	}
	if last := h.lastTurn(); last.ToolCallID != "G" || last.Content != gatedUnknown {
		t.Fatalf("last turn = %+v, want G's unknown answer", last)
	}
	if unlock, ok := h.r.TryLockThread(ownedCtx(), h.convID); !ok {
		t.Fatal("the sweep kept the thread lock")
	} else {
		unlock()
	}
}

type failingStale struct{ *recordStore }

func (failingStale) StaleAccepted(context.Context, string, time.Time) ([]toolapprovals.Record, error) {
	return nil, errRead
}

type failingRunning struct{ *recordStore }

func (failingRunning) Running(context.Context, string) ([]toolapprovals.Record, error) {
	return nil, errRead
}
