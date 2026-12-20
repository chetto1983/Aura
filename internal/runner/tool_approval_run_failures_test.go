package runner

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/agent/agenttest"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// readsThenFails is the record store whose Open and Decided succeed the given number of times,
// then fail; a negative count never fails.
type readsThenFails struct {
	*recordStore
	openOK, decidedOK int
}

func (s *readsThenFails) Open(ctx context.Context, owner, convID string) ([]toolapprovals.Record, error) {
	if s.openOK == 0 {
		return nil, errRead
	}
	s.openOK--
	return s.recordStore.Open(ctx, owner, convID)
}

func (s *readsThenFails) Decided(ctx context.Context, owner, convID string, seq int) ([]toolapprovals.Record, error) {
	if s.decidedOK == 0 {
		return nil, errRead
	}
	s.decidedOK--
	return s.recordStore.Decided(ctx, owner, convID, seq)
}

// latestThenFails is the conversation store whose head reads succeed ok times, then fail.
type latestThenFails struct {
	*fakeConvStore
	ok int
}

func (c *latestThenFails) LatestTurnSeq(ctx context.Context, convID string) (int, error) {
	if c.ok == 0 {
		return 0, errRead
	}
	c.ok--
	return c.fakeConvStore.LatestTurnSeq(ctx, convID)
}

// failingOutcome is the open committer whose record moves fail.
type failingOutcome struct{ *openCommitter }

func (failingOutcome) CommitParkedOutcome(context.Context, string, toolapprovals.Status, toolapprovals.Status, toolapprovals.CallResult, conversations.AppendTurnParams) error {
	return errRead
}

// strictPaths refuses a path that does not reach its anchor, as conversations.Store does.
type strictPaths struct{ PathReader }

func (p strictPaths) PathAfter(ctx context.Context, convID string, leaf, anchor int) (conversations.PathTurn, []conversations.PathTurn, bool, error) {
	at, after, onPath, err := p.PathReader.PathAfter(ctx, convID, leaf, anchor)
	if err == nil && !onPath && leaf == anchor {
		err = conversations.ErrTurnNotFound
	}
	return at, after, onPath, err
}

// parkedConversation adds a second conversation like the harness's own, with an accepted record
// for its G decided at decided.
func (h *openHarness) parkedConversation(t *testing.T, recordID string, decided time.Time) string {
	t.Helper()
	convID := newConvID(t)
	mustCreate(t, h.r, convID)
	raw, err := json.Marshal([]llm.ToolCall{agenttest.MakeToolCall("G", "skill_manage", gatedDeleteArgs)})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []conversations.AppendTurnParams{
		{Role: llm.RoleUser, Content: "tidy up"},
		{Role: llm.RoleAssistant, ToolCalls: raw},
	} {
		p.ConversationID = convID
		if _, err := h.conv.AppendTurnSeq(ownedCtx(), p); err != nil {
			t.Fatal(err)
		}
	}
	h.records.add(toolapprovals.Record{
		ID: recordID, Status: toolapprovals.StatusAccepted, DecidedAt: decided,
		ConversationID: convID, PauseToken: recordID, ToolCallID: "G", AssistantSeq: openParkedSeq,
		ToolName: "skill_manage", ExecuteArgs: json.RawMessage(gatedDeleteArgs), Brief: gatedBrief,
	})
	return convID
}

func (h *openHarness) failOutcomes() {
	h.r.resumeCommitter = failingOutcome{h.r.resumeCommitter.(*openCommitter)}
}

func TestTheSweepCountsEveryConversationItCloses(t *testing.T) {
	lapsed := time.Now().Add(-time.Hour)
	h := newOpenHarness(t)
	h.record("first", "G", toolapprovals.StatusAccepted, lapsed)
	h.parkedConversation(t, "second", lapsed)
	if n, err := h.r.settleStaleRecords(ownedCtx(), time.Now()); err != nil || n != 2 {
		t.Fatalf("closed %d, %v; want both conversations' calls", n, err)
	}
	if h.records.status("first") != toolapprovals.StatusNotRun || h.records.status("second") != toolapprovals.StatusNotRun {
		t.Fatalf("records %s, %s; want both not_run", h.records.status("first"), h.records.status("second"))
	}
}

// A conversation the sweep cannot settle is counted as nothing closed, and its error is logged.
func TestTheSweepLogsAConversationItLeft(t *testing.T) {
	lapsed := time.Now().Add(-time.Hour)
	for name, wire := range map[string]func(h *openHarness){
		"unreadable": func(h *openHarness) { h.r.paths = failingPaths{} },
		"unclosable": func(h *openHarness) { h.failOutcomes() },
	} {
		t.Run(name, func(t *testing.T) {
			logs := captureLogs(t)
			h := newOpenHarness(t)
			h.record("lapsed", "G", toolapprovals.StatusAccepted, lapsed)
			wire(h)
			if n, err := h.r.settleStaleRecords(ownedCtx(), time.Now()); err != nil || n != 0 {
				t.Fatalf("closed %d, %v; want 0 and no error", n, err)
			}
			if out := logs.String(); !strings.Contains(out, "a conversation was left as it was") || !strings.Contains(out, errRead.Error()) {
				t.Fatalf("log = %q, want the left conversation with its error", out)
			}
		})
	}
}

// The sweep's stale-record half failing must not stop the pending expiry that follows it: the
// error is logged, and every due pause still expires.
func TestAStaleRecordFailureLeavesThePendingExpiryRunning(t *testing.T) {
	logs := captureLogs(t)
	h := newOpenHarness(t)
	h.r.toolApprovals = failingStale{h.records}
	due := askuser.Pending{Token: "due", ConversationID: h.convID, ToolCallID: "call-due"}
	committer := &scriptedExpiryCommitter{}
	h.r.approvalExpiry = &scriptedApprovalExpiryStore{due: []askuser.Pending{due}}
	h.r.resumeCommitter = committer
	if n, err := h.r.ExpirePendingApprovals(ownedCtx(), time.Now(), 10); err != nil || n != 1 {
		t.Fatalf("ExpirePendingApprovals = %d, %v; want the due pause expired", n, err)
	}
	if len(committer.claims) != 1 || committer.claims[0].Token != "due" {
		t.Fatalf("claims = %+v, want the due pause's", committer.claims)
	}
	if out := logs.String(); !strings.Contains(out, "stale tool approval records") || !strings.Contains(out, errRead.Error()) {
		t.Fatalf("log = %q, want the stale-record failure", out)
	}
}

func TestALapsedCallThatCannotCloseReportsIt(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now().Add(-time.Hour))
	h.failOutcomes()
	state, _, err := h.r.openParkedTurn(ownedCtx(), h.convID)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := h.r.closeLapsedAccepted(ownedCtx(), h.convID, state, time.Now()); !errors.Is(err, errRead) || n != 0 {
		t.Fatalf("closeLapsedAccepted = %d, %v; want 0 and the commit's error", n, err)
	}
	if _, _, err := h.r.settleParkedTurn(ownedCtx(), h.convID, 0, time.Now()); !errors.Is(err, errRead) {
		t.Fatalf("settleParkedTurn = %v, want the commit's error", err)
	}
}

// Recovery answers only the running calls, whatever their place among the turn's records.
func TestRecoveryAnswersEveryRunningCallAndOnlyThose(t *testing.T) {
	h := newOpenHarness(t, "A", "G", "H")
	h.record("rec-g", "G", toolapprovals.StatusAccepted, time.Now())
	h.record("rec-h", "H", toolapprovals.StatusRunning, time.Now())
	if _, _, err := h.r.settleParkedTurn(ownedCtx(), h.convID, 0, time.Now()); err != nil {
		t.Fatalf("settle: %v", err)
	}
	if g, hs := h.records.status("rec-g"), h.records.status("rec-h"); g != toolapprovals.StatusAccepted || hs != toolapprovals.StatusUnknown {
		t.Fatalf("records G %s, H %s; want G accepted and H unknown", g, hs)
	}
	if last := h.lastTurn(); last.ToolCallID != "H" || last.Content != unknownText("skill_manage", gatedBrief) {
		t.Fatalf("last turn = %+v, want H's unknown answer", last)
	}
}

// Every close that leaves nothing open gives the held steers their clock back.
func TestEachCloseReleasesTheHeldSteers(t *testing.T) {
	msg := "something else"
	for name, tc := range map[string]struct {
		status  toolapprovals.Status
		decided time.Time
		input   turnInput
	}{
		"recovery": {status: toolapprovals.StatusRunning, decided: time.Now()},
		"lapse":    {status: toolapprovals.StatusAccepted, decided: time.Now().Add(-time.Hour)},
		"message":  {status: toolapprovals.StatusAccepted, decided: time.Now(), input: turnInput{visibleUserMsg: &msg}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			steers := &countingSteers{}
			h.r.steerHold = steers
			h.record("rec-1", "G", tc.status, tc.decided)
			_, plan, err := h.r.prepareParkedTurn(ownedCtx(), h.convID, tc.input)
			if err != nil || plan.outcome != 0 {
				t.Fatalf("plan %+v, err %v; want nothing left to run", plan, err)
			}
			if h.records.status("rec-1") == tc.status || steers.releases != 1 {
				t.Fatalf("record %s, releases %d; want the record closed and one release", h.records.status("rec-1"), steers.releases)
			}
		})
	}
}

// A read that fails while the turn is settled is an error, never a conversation with nothing
// parked: the turn neither runs nor closes anything.
func TestASettleReadFailureStopsTheTurn(t *testing.T) {
	msg := "something else"
	for name, tc := range map[string]struct {
		input turnInput
		leaf  int
	}{
		"no message":               {},
		"a message":                {input: turnInput{visibleUserMsg: &msg}},
		"a message on a fork leaf": {input: turnInput{visibleUserMsg: &msg}, leaf: 3},
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
			h.r.toolApprovals = failingRecords{recordStore: h.records, decidedErr: errRead}
			if _, plan, err := h.r.prepareParkedTurn(WithBranchLeaf(ownedCtx(), tc.leaf), h.convID, tc.input); !errors.Is(err, errRead) || plan.outcome != 0 {
				t.Fatalf("plan %+v, err %v; want no plan and the read's error", plan, err)
			}
			if h.records.status("rec-1") != toolapprovals.StatusAccepted {
				t.Fatalf("record = %s, want it left accepted", h.records.status("rec-1"))
			}
		})
	}

	// The re-read after a recovery fails: the recovered call is answered, the error surfaces.
	h := newOpenHarness(t, "A", "G", "H")
	h.record("rec-g", "G", toolapprovals.StatusAccepted, time.Now().Add(-time.Hour))
	h.record("rec-h", "H", toolapprovals.StatusRunning, time.Now().Add(-time.Hour))
	h.r.toolApprovals = &readsThenFails{recordStore: h.records, openOK: -1, decidedOK: 1}
	if _, _, err := h.r.settleParkedTurn(ownedCtx(), h.convID, 0, time.Now()); !errors.Is(err, errRead) {
		t.Fatalf("re-read fails: err = %v, want it", err)
	}
	if h.records.status("rec-g") != toolapprovals.StatusAccepted {
		t.Fatalf("lapsed accept = %s, want it left for the next turn", h.records.status("rec-g"))
	}

	// The message's own read of the open records fails after the settle read them.
	h = newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	h.r.toolApprovals = &readsThenFails{recordStore: h.records, openOK: 1, decidedOK: -1}
	if _, _, err := h.r.prepareParkedTurn(ownedCtx(), h.convID, turnInput{visibleUserMsg: &msg}); !errors.Is(err, errRead) {
		t.Fatalf("the message's read fails: err = %v, want it", err)
	}

	h = newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	h.failOutcomes()
	if _, _, err := h.r.prepareParkedTurn(ownedCtx(), h.convID, turnInput{visibleUserMsg: &msg}); !errors.Is(err, errRead) {
		t.Fatalf("the message's close fails: err = %v, want it", err)
	}
}

func TestAMessageThatCannotReadItsHeadStops(t *testing.T) {
	msg := "something else"
	for name, ok := range map[string]int{"before the close": 0, "after the close": 1} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
			h.r.Conv = &latestThenFails{fakeConvStore: h.conv, ok: ok}
			if _, _, err := h.r.prepareParkedTurn(WithBranchLeaf(ownedCtx(), 3), h.convID, turnInput{visibleUserMsg: &msg}); !errors.Is(err, errRead) {
				t.Fatalf("err = %v, want the head read's error", err)
			}
		})
	}
}

// A result that answers a call of another turn means the parked turn is no longer its path's tail.
func TestAForeignResultAfterTheParkedTurnRunsNothing(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	h.appendTurn(t, conversations.AppendTurnParams{Role: llm.RoleTool, ToolCallID: "X", Content: "another turn's result"})
	if _, plan, err := h.r.prepareParkedTurn(ownedCtx(), h.convID, turnInput{}); err != nil || plan.outcome != parkedTurnNotReady {
		t.Fatalf("plan %+v, err %v; want not ready", plan, err)
	}
}

func TestAnEditThatCannotStartClosesNothing(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	foreign := identityctx.WithIdentityID(context.Background(), "00000000-0000-0000-0000-0000000000f0")
	if err := h.r.CloseParkedTurnForEdit(foreign, h.convID, 1); err == nil {
		t.Fatal("an edit by another identity closed the parked turn")
	}
	h.r.paths = strictPaths{h.paths}
	if err := h.r.CloseParkedTurnForEdit(ownedCtx(), h.convID, 99); !errors.Is(err, conversations.ErrTurnNotFound) {
		t.Fatalf("an edit of a turn the conversation lacks: err = %v, want ErrTurnNotFound", err)
	}
	if h.records.status("rec-1") != toolapprovals.StatusAccepted {
		t.Fatalf("record = %s, want the card left open", h.records.status("rec-1"))
	}
}

// An edit or a message, on a fork or not, settles the parked turn on the path written last: a
// result the store committed but that path lacks is not a result, so the running call is unknown.
// The fork's leaf does not choose the path (A3): the records and their results live on the chain
// written last.
func TestAMessageOrAnEditRecoversARunningCallOnItsOwnPath(t *testing.T) {
	msg := "something else"
	for name, tc := range map[string]struct {
		close func(h *openHarness) error
		want  toolapprovals.Status
	}{
		"an edit": {close: func(h *openHarness) error { return h.r.CloseParkedTurnForEdit(ownedCtx(), h.convID, 1) }, want: toolapprovals.StatusUnknown},
		"a message": {close: func(h *openHarness) error {
			_, _, err := h.r.prepareParkedTurn(ownedCtx(), h.convID, turnInput{visibleUserMsg: &msg})
			return err
		}, want: toolapprovals.StatusUnknown},
		"a message on a fork of turn 1": {close: func(h *openHarness) error {
			_, _, err := h.r.prepareParkedTurn(WithBranchLeaf(ownedCtx(), 1), h.convID, turnInput{visibleUserMsg: &msg})
			return err
		}, want: toolapprovals.StatusUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			h := newOpenHarness(t)
			h.record("rec-1", "G", toolapprovals.StatusRunning, time.Now())
			h.r.toolApprovals = committedRecords{recordStore: h.records, committed: true}
			if err := tc.close(h); err != nil {
				t.Fatal(err)
			}
			if got := h.records.status("rec-1"); got != tc.want {
				t.Fatalf("record = %s, want %s", got, tc.want)
			}
		})
	}
}
