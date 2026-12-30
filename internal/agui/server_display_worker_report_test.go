package agui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/llm"
)

func TestAttachWorkerReportWithoutReasoning(t *testing.T) {
	snap := projectDisplaySnapshotWithFacts(linearTurns([]llm.Message{
		{Role: llm.RoleUser, Content: "run the task"},
		{Role: llm.RoleAssistant, Content: "launch confirmed"},
		{Role: llm.RoleAssistant, Content: "internal report"},
		{Role: llm.RoleAssistant, Content: "consolidated answer"},
	}), "", nil, nil)
	attachTurnReasoning(&snap, []conversations.TurnReasoning{
		{Seq: 2}, {Seq: 3, WorkerReport: true}, {Seq: 4},
	})
	for i, msg := range snap.Messages {
		if msg.WorkerReport != (i == 2) {
			t.Fatalf("message %d: workerReport=%v", i, msg.WorkerReport)
		}
	}
}

// A result Aura wrote by herself reaches the cockpit as a record, with or without reasoning: the
// cockpit offers no Regenerate under one.
func TestAttachTurnReasoning_MarksRecord(t *testing.T) {
	snap := projectDisplaySnapshotWithFacts(linearTurns([]llm.Message{
		{Role: llm.RoleUser, Content: "remind me"},
		{Role: llm.RoleAssistant, Content: "I will"},
		{Role: llm.RoleAssistant, Content: "water the basil"},
	}), "", nil, nil)
	attachTurnReasoning(&snap, []conversations.TurnReasoning{{Seq: 2}, {Seq: 3, Record: true}})
	body, err := json.Marshal(snap.Messages)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if got := strings.Count(string(body), `"record":true`); got != 1 || !snap.Messages[2].Record {
		t.Fatalf("record marks = %d, want one on the third message: %s", got, body)
	}
}
