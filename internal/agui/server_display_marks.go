package agui

// What a snapshot's messages carry beside their turns: the reasoning, the files, the calls that wait
// and the marks of what never ran. Each is read apart and joined by the turn's seq.

import (
	"github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/types"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// attachTurnReasoning merges the persisted display-only reasoning rows (amendment
// #91 / fix-plan 1.12) onto the snapshot's assistant answer messages: each row lands on
// the message of the same seq. Rows with empty Reasoning (NULL column: pre-migration,
// redacted, disabled) attach nothing — the drawer stays absent, the correct degrade. A
// row whose turn the snapshot does not draw is ignored.
func attachTurnReasoning(snap *displaySnapshotEvent, rows []conversations.TurnReasoning) {
	bySeq := make(map[int]conversations.TurnReasoning, len(rows))
	for _, row := range rows {
		bySeq[row.Seq] = row
	}
	for i := range snap.Messages {
		m := &snap.Messages[i]
		row, ok := bySeq[m.seq]
		if !ok {
			continue
		}
		m.WorkerReport = row.WorkerReport
		m.Record = row.Record
		if row.Record {
			m.followsTold = m.told
		}
		if row.Reasoning == "" {
			continue
		}
		m.Reasoning = row.Reasoning
		m.ReasoningDurationMs = row.DurationMS
	}
}

// markAwaitingInput shows a tool call whose turn is paused on the person's answer as still
// waiting rather than failed. While the pause is pending the call has no result, so
// LoadDisplayTurns pairs it with the crash-recovery placeholder and the projection flags
// that as an error. For a pending call the placeholder is dropped and the call carries
// AwaitingInput instead, which the cockpit renders as still running. Only the placeholder
// goes: a real result the ledger marks failed stays.
//
// A pending pause with no record names its call by the bare id. A parked call waits for its card
// or its continuation the same way, and open names it with its turn (D20, T7-M1): only that
// turn's call waits, and the same id in an older round keeps its own placeholder.
func markAwaitingInput(snap *displaySnapshotEvent, pending map[string]struct{}, open map[toolapprovals.CallKey]struct{}) {
	if len(pending) == 0 && len(open) == 0 {
		return
	}
	awaiting := func(seq int, id string) bool {
		_, paused := pending[id]
		_, parked := open[toolapprovals.CallKey{AssistantSeq: seq, ToolCallID: id}]
		return paused || parked
	}
	for i := range snap.Messages {
		m := &snap.Messages[i]
		for j := range m.ToolCalls {
			if awaiting(m.seq, m.ToolCalls[j].ID) {
				m.ToolCalls[j].AwaitingInput = true
			}
		}
	}
	hideMessages(snap, func(m *displaySnapshotMessage) bool {
		return m.recoveryPlaceholder && awaiting(m.callSeq, m.ToolCallID)
	})
}

// markHeldToolTurns flags the messages of the tool turns that answer a call held behind a
// parked one. A seq the snapshot does not draw is ignored.
func markHeldToolTurns(snap *displaySnapshotEvent, seqs []int) {
	held := make(map[int]bool, len(seqs))
	for _, seq := range seqs {
		held[seq] = true
	}
	for i := range snap.Messages {
		if m := &snap.Messages[i]; m.seq > 0 && m.Role == types.RoleTool && held[m.seq] {
			m.Held = true
		}
	}
}

// markInterruptedTurns puts each interrupted round's reason code on its assistant message. A seq
// the snapshot does not draw as an assistant message is ignored.
func markInterruptedTurns(snap *displaySnapshotEvent, turns []conversations.InterruptedTurn) {
	reasons := make(map[int]conversations.InterruptedReason, len(turns))
	for _, turn := range turns {
		reasons[turn.Seq] = turn.Reason
	}
	for i := range snap.Messages {
		if m := &snap.Messages[i]; m.seq > 0 && m.Role == types.RoleAssistant {
			if reason, ok := reasons[m.seq]; ok {
				m.Interrupted = reason
			}
		}
	}
}

// attachTurnAttachments merges each user turn's attachment ids onto the message of the same
// seq.
//
// This is the whole point of the column: before it, the cockpit could only zip a thread's
// assets onto user turns by position, putting an image sent with the third message against
// the first. Fail-soft in both directions — a row whose turn the snapshot does not draw is
// ignored, a message no row names keeps nothing.
func attachTurnAttachments(snap *displaySnapshotEvent, rows []conversations.TurnAttachments) {
	bySeq := make(map[int][]string, len(rows))
	for _, row := range rows {
		bySeq[row.Seq] = row.IDs
	}
	for i := range snap.Messages {
		if ids, ok := bySeq[snap.Messages[i].seq]; ok {
			snap.Messages[i].AttachmentIDs = ids
		}
	}
}
