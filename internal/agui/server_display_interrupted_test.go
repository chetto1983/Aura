package agui

import (
	"errors"
	"testing"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
)

const interruptedNotice = "[run interrupted before it produced an answer: the run was stopped; " +
	"the question above is unanswered — send it again to retry]"

// Migration 0164: the snapshot carries the reason code of a round that ended with no answer on
// that assistant message, read from the column, so the cockpit can say it in the reader's
// language. The English content rides along unchanged for a cockpit that does not know the code.
// A turn without a row is left alone even when its text is the same sentence, and a code the
// store returns for a turn that is not an assistant answer marks nothing.
func TestSnapshotCarriesTheInterruptedReasonCodeOfAMarkedTurnOnly(t *testing.T) {
	server := NewServer(nil, &fakeConvStore{
		known: map[string]bool{openCallThread: true},
		turns: map[string][]conversations.DisplayTurn{openCallThread: {
			{Seq: 1, ParentSeq: 0, Message: llm.Message{Role: llm.RoleUser, Content: "summarise the report"}},
			{Seq: 2, ParentSeq: 1, Message: llm.Message{Role: llm.RoleAssistant, Content: interruptedNotice}},
			{Seq: 3, ParentSeq: 2, Message: llm.Message{Role: llm.RoleUser, Content: "summarise the report"}},
			{Seq: 4, ParentSeq: 3, Message: llm.Message{Role: llm.RoleAssistant, Content: interruptedNotice}},
		}},
		interrupted: map[string][]conversations.InterruptedTurn{openCallThread: {
			{Seq: 2, Reason: conversations.InterruptedStopped},
			{Seq: 3, Reason: conversations.InterruptedTimeout},
		}},
	}, ServerConfig{})
	messages := servedSnapshotWire(t, server, openCallThread)

	if marked := messageByID(t, messages, "msg-2"); marked.Interrupted != "stopped" || marked.Content != interruptedNotice {
		t.Fatalf("the interrupted turn = %+v, want code stopped beside its unchanged content", marked)
	}
	for _, id := range []string{"msg-1", "msg-3", "msg-4"} {
		if m := messageByID(t, messages, id); m.Interrupted != "" {
			t.Fatalf("%s = %+v, want no code: only the column marks a turn, never its text", id, m)
		}
	}
}

// A failed read of the codes serves the thread anyway: the interrupted turn reads as the English
// text it is stored as, the fallback every other display-only decoration has.
func TestSnapshotServesAnInterruptedTurnAsItsTextWhenTheCodesCannotBeRead(t *testing.T) {
	server := NewServer(nil, &fakeConvStore{
		known: map[string]bool{openCallThread: true},
		turns: map[string][]conversations.DisplayTurn{openCallThread: {
			{Seq: 1, ParentSeq: 0, Message: llm.Message{Role: llm.RoleUser, Content: "summarise the report"}},
			{Seq: 2, ParentSeq: 1, Message: llm.Message{Role: llm.RoleAssistant, Content: interruptedNotice}},
		}},
		interrupted:    map[string][]conversations.InterruptedTurn{openCallThread: {{Seq: 2, Reason: conversations.InterruptedStopped}}},
		interruptedErr: errors.New("connection reset"),
	}, ServerConfig{})
	messages := servedSnapshotWire(t, server, openCallThread)

	if m := messageByID(t, messages, "msg-2"); m.Interrupted != "" || m.Content != interruptedNotice {
		t.Fatalf("the interrupted turn = %+v, want its text and no code", m)
	}
}

// Shape B of the 2026-11-30 review: the reorder drew a waiting call's result before a delivery and
// an interrupted round's notice, each one place later than its own turn. The code follows the
// notice by the turn it was rebuilt from, and the delivery now drawn at the notice's old place
// keeps its text.
func TestSnapshotPutsTheCodeOnTheNoticeTheReorderMoved(t *testing.T) {
	var call llm.ToolCall
	call.ID, call.Type, call.Function.Name, call.Function.Arguments = "c1", "function", "web_search", "{}"
	server := NewServer(nil, &fakeConvStore{
		known: map[string]bool{openCallThread: true},
		turns: map[string][]conversations.DisplayTurn{openCallThread: {
			{Seq: 1, ParentSeq: 0, Message: llm.Message{Role: llm.RoleUser, Content: "cerca il meteo"}},
			{Seq: 2, ParentSeq: 1, Message: llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{call}}},
			{Seq: 3, ParentSeq: 2, MovedFrom: 5, Message: llm.Message{Role: llm.RoleTool, ToolCallID: "c1", Content: "sunny"}},
			{Seq: 4, ParentSeq: 3, MovedFrom: 3, Message: llm.Message{Role: llm.RoleAssistant, Content: "DELIVERY Buongiorno"}},
			{Seq: 5, ParentSeq: 4, MovedFrom: 4, Message: llm.Message{Role: llm.RoleAssistant, Content: interruptedNotice}},
		}},
		interrupted: map[string][]conversations.InterruptedTurn{openCallThread: {{Seq: 4, Reason: conversations.InterruptedUnavailable}}},
	}, ServerConfig{})
	messages := servedSnapshotWire(t, server, openCallThread)

	if notice := messageByID(t, messages, "msg-5"); notice.Interrupted != "unavailable" {
		t.Fatalf("the moved notice = %+v, want the code of its own turn", notice)
	}
	if delivery := messageByID(t, messages, "msg-4"); delivery.Interrupted != "" || delivery.Content != "DELIVERY Buongiorno" {
		t.Fatalf("the delivery at the notice's old place = %+v, want its text and no code", delivery)
	}
}

// The 2026-11-28 lab VM shape with every display-only read on it (review round 2): a worker's
// report and then a user turn with an attachment land while the second call of a batch still
// waits, and that call's held result comes last. The reorder draws the result at the report's
// place and moves the report and the user turn one place later. Each read names the persisted
// turn, so each follows its own message: held on the result, the report's flag and reasoning on
// the report, the attachment on the user turn. The slot join put each on the message before.
func TestSnapshotJoinsEveryDisplayReadOnTheTurnAMovedMessageCameFrom(t *testing.T) {
	calls := []llm.ToolCall{gatedCall("c1"), gatedCall("c2")}
	server := NewServer(nil, &fakeConvStore{
		known: map[string]bool{openCallThread: true},
		turns: map[string][]conversations.DisplayTurn{openCallThread: {
			{Seq: 1, ParentSeq: 0, Message: llm.Message{Role: llm.RoleUser, Content: "tidy up"}},
			{Seq: 2, ParentSeq: 1, Message: llm.Message{Role: llm.RoleAssistant, ToolCalls: calls}},
			{Seq: 3, ParentSeq: 2, Message: llm.Message{Role: llm.RoleTool, ToolCallID: "c1", Content: "done"}},
			{Seq: 4, ParentSeq: 3, MovedFrom: 6, Message: llm.Message{Role: llm.RoleTool, ToolCallID: "c2", Content: "Not run"}},
			{Seq: 5, ParentSeq: 4, MovedFrom: 4, Message: llm.Message{Role: llm.RoleAssistant, Content: "worker report"}},
			{Seq: 6, ParentSeq: 5, MovedFrom: 5, Message: llm.Message{Role: llm.RoleUser, Content: "and this file"}},
		}},
		held:        map[string][]int{openCallThread: {6}},
		reasonings:  map[string][]conversations.TurnReasoning{openCallThread: {{Seq: 4, Reasoning: "worker cot", WorkerReport: true}}},
		attachments: map[string][]conversations.TurnAttachments{openCallThread: {{Seq: 5, IDs: []string{"asset-1"}}}},
	}, ServerConfig{})
	messages := servedSnapshotWire(t, server, openCallThread)

	if held := messageByID(t, messages, "msg-4"); !held.Held || held.WorkerReport || held.Reasoning != "" {
		t.Fatalf("the moved held result = %+v, want held and nothing of the report's", held)
	}
	if report := messageByID(t, messages, "msg-5"); !report.WorkerReport || report.Reasoning != "worker cot" || len(report.AttachmentIDs) != 0 {
		t.Fatalf("the moved report = %+v, want its flag and reasoning and no attachment", report)
	}
	if user := messageByID(t, messages, "msg-6"); len(user.AttachmentIDs) != 1 || user.AttachmentIDs[0] != "asset-1" {
		t.Fatalf("the moved user turn = %+v, want its attachment", user)
	}
}
