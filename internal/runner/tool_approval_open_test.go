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
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// recordStore is the record half of aura.tool_approvals over memory, with the store's state table.
type recordStore struct {
	mu      sync.Mutex
	records []toolapprovals.Record
}

func (s *recordStore) add(rec toolapprovals.Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = append(s.records, rec)
}

func (s *recordStore) status(id string) toolapprovals.Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rec := range s.records {
		if rec.ID == id {
			return rec.Status
		}
	}
	return ""
}

func (s *recordStore) list(keep func(toolapprovals.Record) bool) []toolapprovals.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []toolapprovals.Record
	for _, rec := range s.records {
		if keep(rec) {
			out = append(out, rec)
		}
	}
	return out
}

func (s *recordStore) Open(_ context.Context, _, conversationID string) ([]toolapprovals.Record, error) {
	return s.list(func(rec toolapprovals.Record) bool {
		return rec.ConversationID == conversationID && slices.Contains(
			[]toolapprovals.Status{toolapprovals.StatusPending, toolapprovals.StatusAccepted, toolapprovals.StatusRunning}, rec.Status)
	}), nil
}

func (s *recordStore) Decided(_ context.Context, _, conversationID string, assistantSeq int) ([]toolapprovals.Record, error) {
	return s.list(func(rec toolapprovals.Record) bool {
		return rec.ConversationID == conversationID && rec.AssistantSeq == assistantSeq
	}), nil
}

func (s *recordStore) Transition(_ context.Context, _, id string, from, to toolapprovals.Status) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.records {
		if s.records[i].ID == id && s.records[i].Status == from {
			s.records[i].Status = to
			return nil
		}
	}
	return toolapprovals.ErrUnavailable
}

func (*recordStore) ResultCommitted(context.Context, string, toolapprovals.Record) (bool, error) {
	return false, nil
}

func (s *recordStore) StaleAccepted(_ context.Context, _ string, before time.Time) ([]toolapprovals.Record, error) {
	return s.list(func(rec toolapprovals.Record) bool {
		return rec.Status == toolapprovals.StatusAccepted && rec.DecidedAt.Before(before)
	}), nil
}

func (s *recordStore) Running(context.Context, string) ([]toolapprovals.Record, error) {
	return s.list(func(rec toolapprovals.Record) bool { return rec.Status == toolapprovals.StatusRunning }), nil
}

func (*recordStore) SetScope(context.Context, string, string, string) error { return nil }

// openCommitter closes a record and appends its call's answer in one step, as the pool committer
// does in one transaction.
type openCommitter struct {
	*splitResumeCommitter
	conv    *fakeConvStore
	records *recordStore
}

func (*openCommitter) HasToolApprovals() bool { return true }

func (c *openCommitter) CommitParkedOutcome(ctx context.Context, id string, from, to toolapprovals.Status, turn conversations.AppendTurnParams) error {
	if err := c.records.Transition(ctx, "", id, from, to); err != nil {
		return err
	}
	return c.conv.AppendTurn(ctx, turn)
}

// convPaths reads the fake conversation's one path. A turn's write time is its seq's entry in
// written, zero when absent.
type convPaths struct {
	conv    *fakeConvStore
	written map[int]time.Time
}

func (p convPaths) PathAfter(_ context.Context, convID string, leafSeq, anchorSeq int) (conversations.PathTurn, []conversations.PathTurn, bool, error) {
	p.conv.mu.Lock()
	defer p.conv.mu.Unlock()
	var anchor conversations.PathTurn
	var after []conversations.PathTurn
	found := false
	for _, t := range p.conv.turns[convID] {
		if leafSeq > 0 && t.Seq > leafSeq {
			break
		}
		pt := conversations.PathTurn{Seq: t.Seq, Role: t.Role, ToolCallID: t.ToolCallID, CreatedAt: p.written[t.Seq]}
		for _, c := range decodeToolCallsForFake(t.ToolCalls) {
			pt.Calls = append(pt.Calls, c.ID)
		}
		switch {
		case t.Seq == anchorSeq:
			anchor, found = pt, true
		case found:
			after = append(after, pt)
		}
	}
	return anchor, after, found, nil
}

// openHarness is a conversation whose park round left assistant{A, G} and A's result, with G's
// record in records, on a runner wired with the record store and the path reader.
type openHarness struct {
	r       *Runner
	conv    *fakeConvStore
	pause   *fakePauseStore
	records *recordStore
	paths   convPaths
	convID  string
	client  *agenttest.FakeClient
}

const openParkedSeq = 2

func newOpenHarness(t *testing.T, calls ...string) *openHarness {
	t.Helper()
	client := agenttest.NewFakeClient(agenttest.TextChunks("stop", "done"))
	r, conv, pause := newTestRunner(t, client)
	h := &openHarness{r: r, conv: conv, pause: pause, records: &recordStore{}, convID: newConvID(t), client: client}
	h.paths = convPaths{conv: conv, written: map[int]time.Time{}}
	r.resumeCommitter = &openCommitter{splitResumeCommitter: newSplitResumeCommitter(conv, pause), conv: conv, records: h.records}
	r.toolApprovals, r.paths = h.records, h.paths
	mustCreate(t, r, h.convID)
	if len(calls) == 0 {
		calls = []string{"A", "G"}
	}
	toolCalls := make([]llm.ToolCall, len(calls))
	for i, id := range calls {
		toolCalls[i] = agenttest.MakeToolCall(id, "skill_manage", gatedDeleteArgs)
	}
	raw, err := json.Marshal(toolCalls)
	if err != nil {
		t.Fatal(err)
	}
	h.appendTurn(t, conversations.AppendTurnParams{Role: llm.RoleUser, Content: "tidy up"})
	h.appendTurn(t, conversations.AppendTurnParams{Role: llm.RoleAssistant, ToolCalls: raw})
	h.appendTurn(t, conversations.AppendTurnParams{Role: llm.RoleTool, ToolCallID: "A", Content: "ran read_notes"})
	return h
}

func (h *openHarness) appendTurn(t *testing.T, p conversations.AppendTurnParams) int {
	t.Helper()
	p.ConversationID = h.convID
	seq, err := h.conv.AppendTurnSeq(ownedCtx(), p)
	if err != nil {
		t.Fatal(err)
	}
	return seq
}

func (h *openHarness) record(id, callID string, status toolapprovals.Status, decided time.Time) {
	h.records.add(toolapprovals.Record{
		ID: id, Status: status, DecidedAt: decided,
		ConversationID: h.convID, PauseToken: id, ToolCallID: callID, AssistantSeq: openParkedSeq,
		ToolName: "skill_manage", ExecuteArgs: json.RawMessage(gatedDeleteArgs), Brief: gatedBrief,
	})
}

func (h *openHarness) pendingCard(t *testing.T, token, callID string) {
	t.Helper()
	if err := h.pause.Insert(ownedCtx(), askuser.InsertParams{Token: token, ConversationID: h.convID, Kind: "approval", ToolCallID: callID}); err != nil {
		t.Fatal(err)
	}
}

func TestOpenParkedTurnCountsPendingAcceptedAndRunning(t *testing.T) {
	for _, status := range []toolapprovals.Status{toolapprovals.StatusPending, toolapprovals.StatusAccepted, toolapprovals.StatusRunning} {
		h := newOpenHarness(t)
		h.record("rec-1", "G", status, time.Now())
		if _, open, err := h.r.openParkedTurn(ownedCtx(), h.convID); err != nil || !open {
			t.Fatalf("%s: open = %v, %v; want open", status, open, err)
		}
	}
	for _, status := range []toolapprovals.Status{toolapprovals.StatusDone, toolapprovals.StatusDeclined, toolapprovals.StatusNotRun} {
		h := newOpenHarness(t)
		h.record("rec-1", "G", status, time.Now())
		if _, open, err := h.r.openParkedTurn(ownedCtx(), h.convID); err != nil || open {
			t.Fatalf("%s: open = %v, %v; want closed", status, open, err)
		}
	}
}

// A draft card of the parked turn counts; an ask_user card of an older turn does not.
func TestReadyNeedsEveryCardOfTheTurnDecided(t *testing.T) {
	h := newOpenHarness(t, "A", "G", "D")
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	h.pendingCard(t, "draft-token", "D")
	state, _, err := h.r.openParkedTurn(ownedCtx(), h.convID)
	if err != nil || state.PendingCards != 1 || state.Ready() {
		t.Fatalf("with the draft pending: state = %+v, %v; want one pending card and not ready", state, err)
	}

	h = newOpenHarness(t, "A", "G")
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	h.pendingCard(t, "older-ask", "Q-older")
	state, _, err = h.r.openParkedTurn(ownedCtx(), h.convID)
	if err != nil || state.PendingCards != 0 || !state.Ready() {
		t.Fatalf("with an older ask_user pending: state = %+v, %v; want ready", state, err)
	}
}

// The window counts from the turn's last decision (M1): a draft resolved after the record's
// decision moves it.
func TestLastDecidedAtReadsRecordsAndPauses(t *testing.T) {
	h := newOpenHarness(t, "A", "G", "D")
	decided := time.Now().Add(-40 * time.Minute)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, decided)
	draftAnswer := h.appendTurn(t, conversations.AppendTurnParams{Role: llm.RoleTool, ToolCallID: "D", Content: "sent"})
	h.paths.written[draftAnswer] = decided.Add(15 * time.Minute)

	state, _, err := h.r.openParkedTurn(ownedCtx(), h.convID)
	if err != nil || !state.LastDecidedAt.Equal(decided.Add(15*time.Minute)) {
		t.Fatalf("LastDecidedAt = %v, %v; want the draft's answer at %v", state.LastDecidedAt, err, decided.Add(15*time.Minute))
	}
	if n, err := h.r.settleStaleRecords(ownedCtx(), time.Now()); err != nil || n != 0 {
		t.Fatalf("settleStaleRecords 25 minutes after the draft = %d, %v; want nothing closed", n, err)
	}
}

// Ruling 1: a prelude stopped after its Starts leaves its records running and appends no
// interrupted turn; the next turn's recovery answers the call right after the parked turn, and
// the model never reads a crash stand-in.
func TestRecordInterruptedRoundSkipsAnOpenParkedTurn(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusRunning, time.Now())
	before := len(h.conv.turns[h.convID])
	cancelled, cancel := context.WithCancel(ownedCtx())
	cancel()
	if err := h.r.recordInterruptedRound(cancelled, &turnTracker{convID: h.convID}, context.Canceled); err != nil {
		t.Fatal(err)
	}
	if got := len(h.conv.turns[h.convID]); got != before {
		t.Fatalf("turns %d -> %d: an interrupted turn landed after the parked turn", before, got)
	}

	if _, err := drain(h.r.Turn(ownedCtx(), h.convID, nil)); err != nil {
		t.Fatalf("next turn: %v", err)
	}
	turns := h.conv.turns[h.convID]
	if next := turns[before]; next.Role != llm.RoleTool || next.ToolCallID != "G" || next.Content != unknownText("skill_manage", gatedBrief) {
		t.Fatalf("the turn after the parked turn's results = %+v, want G's unknown answer", next)
	}
	if h.records.status("rec-1") != toolapprovals.StatusUnknown {
		t.Fatalf("record = %s, want unknown", h.records.status("rec-1"))
	}
	for _, req := range h.client.RecordedRequests() {
		for _, m := range req.Messages {
			if strings.Contains(m.Content, "crash recovery") {
				t.Fatalf("the model read a crash stand-in: %q", m.Content)
			}
		}
	}
}

func TestMintApprovalPauseWaitsForAnOpenParkedTurn(t *testing.T) {
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusPending, time.Time{})
	before := len(h.conv.turns[h.convID])
	_, err := h.r.MintApprovalPause(ownedCtx(), h.convID, "Approva?", json.RawMessage(`{"type":"scheduled_task_approval","task_id":7}`), []string{askuser.ActionAccept})
	if !errors.Is(err, ErrParkedTurnOpen) {
		t.Fatalf("MintApprovalPause = %v, want ErrParkedTurnOpen", err)
	}
	if got := len(h.conv.turns[h.convID]); got != before {
		t.Fatalf("turns %d -> %d, want nothing appended", before, got)
	}
	if err := h.records.Transition(ownedCtx(), "", "rec-1", toolapprovals.StatusPending, toolapprovals.StatusDeclined); err != nil {
		t.Fatal(err)
	}
	if _, err := h.r.MintApprovalPause(ownedCtx(), h.convID, "Approva?", json.RawMessage(`{"type":"scheduled_task_approval","task_id":7}`), []string{askuser.ActionAccept}); err != nil {
		t.Fatalf("MintApprovalPause after the close = %v", err)
	}
}

// leafRecorder is a path reader that records the leaf of every read.
type leafRecorder struct {
	paths  PathReader
	mu     sync.Mutex
	leaves []int
}

func (l *leafRecorder) PathAfter(ctx context.Context, convID string, leafSeq, anchorSeq int) (conversations.PathTurn, []conversations.PathTurn, bool, error) {
	l.mu.Lock()
	l.leaves = append(l.leaves, leafSeq)
	l.mu.Unlock()
	return l.paths.PathAfter(ctx, convID, leafSeq, anchorSeq)
}

// T6-R1: a branch re-run carries its leaf in the turn's input, not on the context. The predicate
// reads the path the turn loads, so every read of the parked turn ends at the fork's leaf: here
// A's result, seq 3.
func TestBranchRerunReadsTheParkedTurnOnTheForksLeaf(t *testing.T) {
	const leaf = 3
	h := newOpenHarness(t)
	h.record("rec-1", "G", toolapprovals.StatusAccepted, time.Now())
	recorder := &leafRecorder{paths: h.paths}
	h.r.paths = recorder
	if _, _, err := h.r.prepareParkedTurn(ownedCtx(), h.convID, turnInput{branchLeaf: leaf}); err != nil {
		t.Fatalf("prepareParkedTurn: %v", err)
	}
	if len(recorder.leaves) == 0 || slices.ContainsFunc(recorder.leaves, func(l int) bool { return l != leaf }) {
		t.Fatalf("path reads ended at %v, want every one at the fork's leaf %d", recorder.leaves, leaf)
	}
}
