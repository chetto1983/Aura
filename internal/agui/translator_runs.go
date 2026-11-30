package agui

import (
	"github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/chetto1983/aura/internal/reasoningtrace"
)

// textRunState coalesces a contiguous run of per-token chunk Events into ONE
// TEXT_MESSAGE_START / N*TEXT_MESSAGE_CONTENT / TEXT_MESSAGE_END lifecycle.
type textRunState struct {
	idgen IDGenerator
	msgID string
	open  bool
	// lastMsgID survives close so a repudiation that arrives after the run ended
	// (the veto fires once the whole content-stop is in) can still name it.
	lastMsgID string
}

// content emits a CONTENT delta, opening the run (START) lazily on the first one.
func (s *textRunState) content(yield func(events.Event, error) bool, delta string) bool {
	if !s.open {
		s.msgID = s.idgen.NewMessageID()
		s.lastMsgID = s.msgID
		s.open = true
		if !yield(events.NewTextMessageStartEvent(s.msgID, events.WithRole("assistant")), nil) {
			return false
		}
	}
	return yield(events.NewTextMessageContentEvent(s.msgID, delta), nil)
}

// close ends an open text run (END) and resets state; a no-op when none is open.
func (s *textRunState) close(yield func(events.Event, error) bool) bool {
	if !s.open {
		return true
	}
	s.open = false
	id := s.msgID
	s.msgID = ""
	return yield(events.NewTextMessageEndEvent(id), nil)
}

// reasoningRunState coalesces a contiguous run of reasoning Events into ONE
// REASONING_START / REASONING_MESSAGE_START / N*REASONING_MESSAGE_CONTENT /
// REASONING_MESSAGE_END / REASONING_END lifecycle, carrying a SEPARATE rsn-
// messageId (distinct from the assistant TEXT_MESSAGE id). It mirrors textRunState
// but the lifecycle has the extra START/END envelope the SDK's REASONING_* family
// requires (REASONING_START wraps REASONING_MESSAGE_*).
type reasoningRunState struct {
	idgen         IDGenerator
	threadID      string
	runID         string
	msgID         string
	open          bool
	showReasoning bool // pass the real delta through (true) vs redact (false, default)
}

// content emits a REASONING_MESSAGE_CONTENT delta, opening the run (REASONING_START
// + REASONING_MESSAGE_START) lazily on the first non-empty delta.
func (s *reasoningRunState) content(yield func(events.Event, error) bool, delta string) bool {
	if !s.open {
		s.msgID = s.idgen.NewReasoningID()
		s.open = true
		reasoningtrace.Record("agui_reasoning_start_event", map[string]any{
			"thread_id":  s.threadID,
			"run_id":     s.runID,
			"message_id": s.msgID,
		})
		if !yield(events.NewReasoningStartEvent(s.msgID), nil) {
			return false
		}
		reasoningtrace.Record("agui_reasoning_message_start_event", map[string]any{
			"thread_id":  s.threadID,
			"run_id":     s.runID,
			"message_id": s.msgID,
			"role":       "assistant",
		})
		if !yield(events.NewReasoningMessageStartEvent(s.msgID, "assistant"), nil) {
			return false
		}
	}
	payload := redactedReasoningDelta
	if s.showReasoning {
		payload = delta
	}
	reasoningtrace.Record("agui_reasoning_content_event", map[string]any{
		"thread_id":  s.threadID,
		"run_id":     s.runID,
		"message_id": s.msgID,
		"chars":      reasoningtrace.RuneLen(delta),
		"redacted":   !s.showReasoning,
	})
	return yield(events.NewReasoningMessageContentEvent(s.msgID, payload), nil)
}

// close ends an open reasoning run (REASONING_MESSAGE_END + REASONING_END) and
// resets state; a no-op when none is open.
func (s *reasoningRunState) close(yield func(events.Event, error) bool) bool {
	if !s.open {
		return true
	}
	s.open = false
	id := s.msgID
	s.msgID = ""
	reasoningtrace.Record("agui_reasoning_message_end_event", map[string]any{
		"thread_id":  s.threadID,
		"run_id":     s.runID,
		"message_id": id,
	})
	if !yield(events.NewReasoningMessageEndEvent(id), nil) {
		return false
	}
	reasoningtrace.Record("agui_reasoning_end_event", map[string]any{
		"thread_id":  s.threadID,
		"run_id":     s.runID,
		"message_id": id,
	})
	return yield(events.NewReasoningEndEvent(id), nil)
}
