package agui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

const openCallThread = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"

func gatedCall(id string) llm.ToolCall {
	var call llm.ToolCall
	call.ID, call.Type, call.Function.Name, call.Function.Arguments = id, "function", "skill_manage", `{"action":"delete","name":"obsolete-skill"}`
	return call
}

// parkedThread is the snapshot rows of two rounds that both called "G": the turn at seq 4 crashed
// before its result (LoadDisplayTurns hangs the recovery placeholder from it), and the turn at
// seq 9 is parked beside a sibling S, whose result is seq 10. Without an answer G's placeholder
// hangs from seq 9; with one, the answer is G's real tool turn at seq 11, after S's result.
func parkedThread(answer string) []conversations.DisplayTurn {
	g := gatedCall("G")
	turns := []conversations.DisplayTurn{
		{Seq: 3, ParentSeq: 0, Message: llm.Message{Role: llm.RoleUser, Content: "tidy up"}},
		{Seq: 4, ParentSeq: 3, Message: llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{g}}},
		{Seq: 0, ParentSeq: 4, Message: llm.Message{Role: llm.RoleTool, ToolCallID: "G", Content: conversations.RecoveryToolResultContent(g)}},
		{Seq: 8, ParentSeq: 4, Message: llm.Message{Role: llm.RoleUser, Content: "try again"}},
		{Seq: 9, ParentSeq: 8, Message: llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{gatedCall("S"), g}}},
		{Seq: 10, ParentSeq: 9, Message: llm.Message{Role: llm.RoleTool, ToolCallID: "S", Content: "sibling ran"}},
	}
	if answer == "" {
		return append(turns, conversations.DisplayTurn{Seq: 0, ParentSeq: 9,
			Message: llm.Message{Role: llm.RoleTool, ToolCallID: "G", Content: conversations.RecoveryToolResultContent(g)}})
	}
	return append(turns, conversations.DisplayTurn{Seq: 11, ParentSeq: 10, Message: llm.Message{Role: llm.RoleTool, ToolCallID: "G", Content: answer}})
}

func servedParkedThread(t *testing.T, answer string, approvals *fakeApprovalStore) []snapshotMessageWire {
	t.Helper()
	server := NewServer(nil, &fakeConvStore{
		known: map[string]bool{openCallThread: true},
		turns: map[string][]conversations.DisplayTurn{openCallThread: parkedThread(answer)},
	}, ServerConfig{})
	server.SetApprovalStore(approvals)
	server.SetToolApprovalCalls(approvals)
	return servedSnapshotWire(t, server, openCallThread)
}

// D20: while an accepted call waits for its continuation it has no result, and the display
// repair pairs it with the crash stand-in. The snapshot shows it waiting instead: awaitingInput
// on the call, and no recovery placeholder for it.
func TestAcceptedCallShowsAwaitingNotCrashed(t *testing.T) {
	messages := servedParkedThread(t, "", &fakeApprovalStore{open: []toolapprovals.CallKey{{AssistantSeq: 9, ToolCallID: "G"}}})
	parked := messageByID(t, messages, "msg-9")
	if !callAwaiting(parked, "G") || callAwaiting(parked, "S") {
		t.Fatalf("parked turn calls = %+v, want only G awaiting", parked.ToolCalls)
	}
	if m, ok := findMessage(messages, "msg-9-G"); ok {
		t.Fatalf("the accepted call kept its recovery placeholder: %+v", m)
	}
}

// XS-G3: the same call id in an older turn is another call. Only the record's own turn waits;
// the crashed call at seq 4 keeps its placeholder and its failure. The declined list marks only
// the declined record's turn too.
func TestRepeatedCallIDInAnOlderTurnIsNotMarked(t *testing.T) {
	t.Run("accepted", func(t *testing.T) {
		messages := servedParkedThread(t, "", &fakeApprovalStore{open: []toolapprovals.CallKey{{AssistantSeq: 9, ToolCallID: "G"}}})
		if callAwaiting(messageByID(t, messages, "msg-4"), "G") {
			t.Fatal("the older turn's call shows as awaiting")
		}
		if crashed := messageByID(t, messages, "msg-4-G"); !crashed.IsError {
			t.Fatalf("the older turn's placeholder lost its failure: %+v", crashed)
		}
	})
	// T7-M1: a pending card of a parked call is keyed by its record's turn too, never by the bare
	// id its pause carries.
	t.Run("pending", func(t *testing.T) {
		approvals := &fakeApprovalStore{
			open: []toolapprovals.CallKey{{AssistantSeq: 9, ToolCallID: "G"}},
			pendings: []askuser.Pending{{Token: "p", Kind: "approval", ConversationID: openCallThread, ToolCallID: "G",
				ResumeContext: json.RawMessage(`{"type":"` + approvaltext.ToolApprovalType + `"}`)}},
		}
		messages := servedParkedThread(t, "", approvals)
		if !callAwaiting(messageByID(t, messages, "msg-9"), "G") {
			t.Fatal("the pending card's own call does not show as awaiting")
		}
		if callAwaiting(messageByID(t, messages, "msg-4"), "G") {
			t.Fatal("the older turn's call shows as awaiting")
		}
		if crashed := messageByID(t, messages, "msg-4-G"); !crashed.IsError {
			t.Fatalf("the older turn's placeholder lost its failure: %+v", crashed)
		}
	})
	t.Run("declined", func(t *testing.T) {
		approvals := &fakeApprovalStore{declined: []askuser.ClosedCall{{PauseToken: "p", ToolCallID: "G", AssistantSeq: 9, Status: string(toolapprovals.StatusDeclined)}}}
		messages := servedParkedThread(t, "The operator declined skill_manage.", approvals)
		if answer := messageByID(t, messages, "msg-11"); !answer.IsError || !answer.Refused {
			t.Fatalf("the declined call's answer = %+v, want refused", answer)
		}
		if crashed := messageByID(t, messages, "msg-4-G"); crashed.Refused {
			t.Fatalf("the older turn's call was marked refused: %+v", crashed)
		}
		if sibling := messageByID(t, messages, "msg-10"); sibling.IsError || sibling.Refused {
			t.Fatalf("the sibling's result was marked: %+v", sibling)
		}
		if approvals.declinedFor != openCallThread {
			t.Fatalf("declined calls read for %q, want %q", approvals.declinedFor, openCallThread)
		}
	})
}

// failingCalls is a record read that fails, as a store outage does.
type failingCalls struct{}

func (failingCalls) Calls(context.Context, string, string) ([]toolapprovals.Call, error) {
	return nil, errors.New("tool approval records unreachable")
}

func (failingCalls) Titles(context.Context, string, []string) (map[string]toolapprovals.Heading, error) {
	return nil, errors.New("tool approval records unreachable")
}

func (failingCalls) Open(context.Context, string, string) ([]toolapprovals.Record, error) {
	return nil, errors.New("tool approval records unreachable")
}

func (failingCalls) PendingMessage(context.Context, string, string) ([]approvaltext.FieldValue, error) {
	return nil, errors.New("tool approval records unreachable")
}

// FW1b m-3: when the parked calls cannot be read, a pending card's call still waits. The pause
// list marks it by its bare id, as before D20, rather than show the crash placeholder beside a
// card that is still up.
func TestAPendingParkedCallStillWaitsWhenItsRecordsCannotBeRead(t *testing.T) {
	server := NewServer(nil, &fakeConvStore{
		known: map[string]bool{openCallThread: true},
		turns: map[string][]conversations.DisplayTurn{openCallThread: parkedThread("")},
	}, ServerConfig{})
	server.SetApprovalStore(&fakeApprovalStore{pendings: []askuser.Pending{{Token: "p", Kind: "approval", ConversationID: openCallThread, ToolCallID: "G",
		ResumeContext: json.RawMessage(`{"type":"` + approvaltext.ToolApprovalType + `"}`)}}})
	server.SetToolApprovalCalls(failingCalls{})
	messages := servedSnapshotWire(t, server, openCallThread)
	if !callAwaiting(messageByID(t, messages, "msg-9"), "G") {
		t.Fatal("the pending card's call does not show as awaiting")
	}
	if m, ok := findMessage(messages, "msg-9-G"); ok {
		t.Fatalf("the pending card's call shows the crash placeholder: %+v", m)
	}
}

// FW1b P219: a parked call keeps its mark after it ran, when it no longer waits, so a tab that
// reattaches to the continuation still knows the turn is the parked one and keeps its text. The
// older round's same id and the sibling are not parked.
func TestADoneParkedCallStaysMarkedParked(t *testing.T) {
	done := toolapprovals.Call{AssistantSeq: 9, ToolCallID: "G", Status: toolapprovals.StatusDone}
	messages := servedParkedThread(t, "deleted", &fakeApprovalStore{calls: []toolapprovals.Call{done}})
	parked := messageByID(t, messages, "msg-9")
	if !callParked(parked, "G") || callParked(parked, "S") || callAwaiting(parked, "G") {
		t.Fatalf("parked turn calls = %+v, want only G parked and none awaiting", parked.ToolCalls)
	}
	if callParked(messageByID(t, messages, "msg-4"), "G") {
		t.Fatal("the older turn's call shows as parked")
	}
}

func callParked(m snapshotMessageWire, id string) bool {
	for _, call := range m.ToolCalls {
		if call.ID == id {
			return call.Parked
		}
	}
	return false
}

// T3-I1: a call held behind a parked one has a synthetic "Not run:" result and no record. It
// replays as a result flagged held (migration 0163), never as a card: not awaiting, not failed,
// not refused, while the parked call's card beside it is up.
func TestHeldCallBehindAParkedOneReplaysAsHeld(t *testing.T) {
	g, h := gatedCall("G"), gatedCall("H")
	server := NewServer(nil, &fakeConvStore{
		known: map[string]bool{openCallThread: true},
		turns: map[string][]conversations.DisplayTurn{openCallThread: {
			{Seq: 3, ParentSeq: 0, Message: llm.Message{Role: llm.RoleUser, Content: "tidy up"}},
			{Seq: 4, ParentSeq: 3, Message: llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{g, h}}},
			{Seq: 5, ParentSeq: 4, Message: llm.Message{Role: llm.RoleTool, ToolCallID: "H",
				Content: "Not run: this call comes after skill_manage in a batch that runs in order."}},
			{Seq: 0, ParentSeq: 4, Message: llm.Message{Role: llm.RoleTool, ToolCallID: "G", Content: conversations.RecoveryToolResultContent(g)}},
		}},
		held: map[string][]int{openCallThread: {5}},
	}, ServerConfig{})
	server.SetApprovalStore(&fakeApprovalStore{pendings: []askuser.Pending{{Token: "p", Kind: "approval", ConversationID: openCallThread, ToolCallID: "G"}}})
	messages := servedSnapshotWire(t, server, openCallThread)

	if parked := messageByID(t, messages, "msg-4"); !callAwaiting(parked, "G") || callAwaiting(parked, "H") {
		t.Fatalf("calls = %+v, want only G awaiting", parked.ToolCalls)
	}
	if held := messageByID(t, messages, "msg-5"); held.IsError || held.Refused || !held.Held {
		t.Fatalf("the held call's result = %+v, want held, neither failed nor refused", held)
	}
	if parkedAnswer := messageByID(t, messages, "msg-4"); parkedAnswer.Held {
		t.Fatalf("the parked turn = %+v, want not held", parkedAnswer)
	}
}

// snapshotMessageWire is a snapshot message as the cockpit reads it, with its id and calls.
type snapshotMessageWire struct {
	ID             string   `json:"id"`
	Content        string   `json:"content"`
	ToolCallID     string   `json:"toolCallId"`
	IsError        bool     `json:"isError"`
	Refused        bool     `json:"refused"`
	Held           bool     `json:"held"`
	OutcomeUnknown bool     `json:"outcomeUnknown"`
	Interrupted    string   `json:"interrupted"`
	WorkerReport   bool     `json:"workerReport"`
	Reasoning      string   `json:"reasoning"`
	AttachmentIDs  []string `json:"attachmentIds"`
	ToolCalls      []struct {
		ID            string `json:"id"`
		AwaitingInput bool   `json:"awaitingInput"`
		Parked        bool   `json:"parked"`
	} `json:"toolCalls"`
}

func servedSnapshotWire(t *testing.T, server *Server, threadID string) []snapshotMessageWire {
	t.Helper()
	return snapshotWireFor(t, server, httptest.NewRequest(http.MethodGet, "/threads/"+threadID+"/messages", nil))
}

// snapshotWireFor serves one snapshot request, for a caller that has to put an owner on it.
func snapshotWireFor(t *testing.T, server *Server, req *http.Request) []snapshotMessageWire {
	t.Helper()
	rec := httptest.NewRecorder()
	server.Mux().ServeHTTP(rec, req)
	var decoded struct {
		Messages []snapshotMessageWire `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status %d, decode %v: %s", rec.Code, err, rec.Body)
	}
	return decoded.Messages
}

func findMessage(messages []snapshotMessageWire, id string) (snapshotMessageWire, bool) {
	for _, m := range messages {
		if m.ID == id {
			return m, true
		}
	}
	return snapshotMessageWire{}, false
}

func messageByID(t *testing.T, messages []snapshotMessageWire, id string) snapshotMessageWire {
	t.Helper()
	m, ok := findMessage(messages, id)
	if !ok {
		t.Fatalf("no message %s in %+v", id, messages)
	}
	return m
}

func callAwaiting(m snapshotMessageWire, id string) bool {
	for _, call := range m.ToolCalls {
		if call.ID == id {
			return call.AwaitingInput
		}
	}
	return false
}

// A pending pause keeps today's bare-id match: it has no record to key it by.
func TestPendingPauseStillMarksByItsBareID(t *testing.T) {
	messages := servedParkedThread(t, "", &fakeApprovalStore{pendings: []askuser.Pending{{ConversationID: openCallThread, ToolCallID: "G"}}})
	if !callAwaiting(messageByID(t, messages, "msg-9"), "G") {
		t.Fatal("a pending pause's call is not awaiting")
	}
}
