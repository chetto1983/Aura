package swarm

import (
	"context"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/llm"
)

// fakePauseAndPark is an in-memory PauseAndPark double: it records every
// (pause, park) pair OpenPauseAndPark is asked to write and returns a scripted
// (parked, err) result, so openPauseAndPark's success/lease-lost/error branches
// (delegation_run.go, exercised from delegation_queue_unit_test.go) are all testable
// without a database. Zero value = "always parks", matching every other fake-store
// default in this package's tests.
type fakePauseAndPark struct {
	mu     sync.Mutex
	calls  []fakePauseAndParkCall
	parked bool
	err    error
}

type fakePauseAndParkCall struct {
	pause askuser.InsertParams
	park  documents.ParkAwaitingInputRequest
}

func newFakePauseAndPark() *fakePauseAndPark {
	return &fakePauseAndPark{parked: true}
}

func (f *fakePauseAndPark) OpenPauseAndPark(_ context.Context, pause askuser.InsertParams, park documents.ParkAwaitingInputRequest) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fakePauseAndParkCall{pause: pause, park: park})
	if f.err != nil {
		return false, f.err
	}
	return f.parked, nil
}

func (f *fakePauseAndPark) callsSnapshot() []fakePauseAndParkCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakePauseAndParkCall(nil), f.calls...)
}

// delegation_resume_test.go is the daemon-free (no build tag, no Postgres) half of
// 51-06b Task 1/2's own pause/park coverage: mintFreshUUID, openPauseAndPark, and buildResumeTurns'
// answer-substitution mechanism. DelegationResumeObserver.ProcessOnce and the end-to-end
// runChild resume/tool-promotion proofs live in delegation_resume_observer_test.go, split
// out to stay under CLAUDE.md's 600-LOC ceiling. The atomic pause-and-park transaction
// itself (PauseAndPark) is a consumer-declared interface satisfied at cmd/aura and proven
// live under db_integration (delegation_resume_db_test.go).

// TestMintFreshUUIDProducesDistinctValidUUIDs pins the fence/token minting Task 1
// depends on for D-12/D-13: every call must succeed and no two calls may collide.
func TestMintFreshUUIDProducesDistinctValidUUIDs(t *testing.T) {
	a, err := mintFreshUUID()
	if err != nil {
		t.Fatalf("mintFreshUUID: %v", err)
	}
	b, err := mintFreshUUID()
	if err != nil {
		t.Fatalf("mintFreshUUID: %v", err)
	}
	if a == "" || b == "" {
		t.Fatal("mintFreshUUID returned an empty string")
	}
	if a == b {
		t.Fatal("two mintFreshUUID calls returned the same value")
	}
}

// A worker's question is asked by its card alone: no turn, no steer, and the channel that shows cards
// only when told is told of this one. What the worker had delivered goes on with it.
func TestAWorkersQuestionIsItsCardAlone(t *testing.T) {
	parker := newFakePauseAndPark()
	results, recorder := &fakeJobResults{}, &fakeConversationRecorder{}
	var asked []string
	l := &DelegationClaimLoop{
		PauseParker: parker,
		Delivery: &DelegationDelivery{Results: results, Recorder: recorder, Asked: func(_ context.Context, owner, conv, token string) {
			asked = append(asked, owner+" "+conv+" "+token)
		}},
	}
	job := documents.IngestionJob{ID: "j1", IdentityID: "identity-1"}
	before, now := ReportFile{AssetID: "a1", FileName: "one.xlsx"}, ReportFile{AssetID: "a2", FileName: "two.xlsx"}
	payload := DelegationPayload{Goal: "g", ConversationID: "conv-7", FanoutKey: "f-test", Resume: &DelegationResumeState{Files: []ReportFile{before}}}
	if err := l.openPauseAndPark(t.Context(), job, payload, ChildReport{Question: "which inbox?", ToolCallID: "call-1", Files: []ReportFile{now}}, nil); err != nil {
		t.Fatal(err)
	}
	if len(results.results) != 0 || len(recorder.appended) != 0 {
		t.Fatalf("the question queued %d results and wrote %d turns, want none", len(results.results), len(recorder.appended))
	}
	calls := parker.callsSnapshot()
	if len(calls) != 1 || len(asked) != 1 || asked[0] != "identity-1 conv-7 "+calls[0].pause.Token {
		t.Fatalf("asked %v for the pauses %+v, want this one's card", asked, calls)
	}
	parked, err := delegationPayloadFromMap(calls[0].park.Payload)
	if err != nil || len(parked.deliveredBefore()) != 2 || parked.deliveredBefore()[0] != before || parked.deliveredBefore()[1] != now {
		t.Fatalf("parked with the files %+v, %v, want both", parked.deliveredBefore(), err)
	}

	parker.parked = false
	if err := l.openPauseAndPark(t.Context(), job, payload, ChildReport{Question: "again?"}, nil); err != nil || len(asked) != 1 {
		t.Fatalf("a pause that was not written was asked: %v, %v", asked, err)
	}
}

// TestBuildResumeTurnsAppendsTheAnswerAsTheToolResult is the entire "how the answer
// becomes the tool result" mechanism (Task 2): the persisted history followed by ONE
// RoleTool message whose ToolCallID matches the pending ask_user call and whose
// Content is the operator's answer -- nothing reordered, nothing dropped.
func TestBuildResumeTurnsAppendsTheAnswerAsTheToolResult(t *testing.T) {
	state := &DelegationResumeState{
		PendingToolCallID: "call-1",
		AnswerContent:     "the answer",
		History: []llm.Message{
			{Role: llm.RoleUser, Content: "brief"},
			{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "call-search"}}},
			{Role: llm.RoleTool, ToolCallID: "call-search", Content: "search result"},
			{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: "call-1"}}},
		},
	}
	turns := buildResumeTurns(state)
	if len(turns) != len(state.History)+1 {
		t.Fatalf("buildResumeTurns returned %d turns, want %d (history + 1 answer)", len(turns), len(state.History)+1)
	}
	for i, h := range state.History {
		if turns[i].Role != h.Role || turns[i].Content != h.Content {
			t.Fatalf("turn[%d] = %+v, want the persisted history preserved verbatim, got %+v", i, h, turns[i])
		}
	}
	last := turns[len(turns)-1]
	if last.Role != llm.RoleTool {
		t.Fatalf("last turn role = %q, want RoleTool", last.Role)
	}
	if last.ToolCallID != "call-1" {
		t.Fatalf("last turn ToolCallID = %q, want the pending ask_user call id", last.ToolCallID)
	}
	if last.Content != "the answer" {
		t.Fatalf("last turn Content = %q, want the operator's answer", last.Content)
	}
}

// TestBuildResumeTurnsOnEmptyHistoryStillAppendsTheAnswer covers the degenerate case:
// even with no persisted history the answer turn is still appended (never silently
// dropped), so a malformed/empty DelegationResumeState fails loudly downstream
// (a lone RoleTool turn with no preceding assistant turn) rather than here.
func TestBuildResumeTurnsOnEmptyHistoryStillAppendsTheAnswer(t *testing.T) {
	turns := buildResumeTurns(&DelegationResumeState{PendingToolCallID: "call-x", AnswerContent: "yes"})
	if len(turns) != 1 {
		t.Fatalf("buildResumeTurns(empty history) = %d turns, want 1", len(turns))
	}
	if turns[0].ToolCallID != "call-x" || turns[0].Content != "yes" {
		t.Fatalf("turns[0] = %+v, want the answer turn", turns[0])
	}
}
