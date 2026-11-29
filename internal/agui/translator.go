package agui

import (
	"iter"
	"sort"
	"time"

	"github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/types"
	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/reasoningtrace"
)

// ArtifactEventName is the stable AG-UI CUSTOM-event name the artifact branch
// emits (D-06). A channel consumer keys on this name to render a delivered file
// (Telegram → sendDocument, CLI → print path, AG-UI HTTP → pass-through). It is
// namespaced so it never collides with another application's custom events.
// Exported so the channel consumers (e.g. telegram artifact.go, plan 13-06) key
// on the SAME canonical name rather than a duplicated magic string.
const ArtifactEventName = "aura.artifact"

// DisplayEventName is the stable AG-UI CUSTOM-event name the typed-display branch
// emits (Phase 26, D-PROTO). It is the additive twin of ArtifactEventName: the
// cockpit sseAdapter keys on this name to attach the DisplayPayload to the matching
// tool part by tool_call_id. Namespaced so it never collides with another
// application's custom events.
const DisplayEventName = "aura.display"

// SwarmWorkerEventName is the stable CUSTOM-event name shared by the live
// worker-status stream, the swarm chip, and the worker picker.
const SwarmWorkerEventName = "aura.swarm.worker"

// ViewEventName is the stable AG-UI CUSTOM-event name the MCP Apps branch emits:
// a mounted server bound this tool to a `ui://` document, and here is the payload
// that document renders (internal/agent/mcptools/bridge_views.go).
//
// It carries the DESCRIPTOR, never the HTML. The document is static per server
// and would otherwise be re-sent on every call — the surface that renders fetches
// it once, by (server, resource_uri), from an authenticated Aura route.
const ViewEventName = "aura.mcp_view"

// ToolOutcomeEventName names a call that did not succeed, right behind its TOOL_CALL_RESULT,
// which has no error field: {"tool_call_id", "outcome": "error" | "refused" | "held"}. A held
// call never ran: it came after a parked one in a batch that runs in order, or the run had
// stopped.
const ToolOutcomeEventName = "aura.tool_outcome"

// SteerEventName is the stable AG-UI CUSTOM-event name the mid-turn steer
// echo emits (amendment #132, STEER-03): every operator redirect that drains
// into a round is echoed on the wire under this name, carrying the same
// channel-agnostic structural payload drainSteer built
// (internal/agent/llm_agent_steer.go's Actions.SteerDelta). It rides the
// SAME fixed-cap replay ring every other CUSTOM frame does — a reload, a
// resume (Last-Event-ID), or a later replay all reconstruct it from that one
// ring, with no special-cased storage of its own.
const SteerEventName = "aura.steer"

// DiscardEventName is the stable AG-UI CUSTOM-event name the repudiation branch
// emits (amendment #191): the agent threw away the prose it had already streamed on
// the named TEXT_MESSAGE — a content-stop the completion/verification gate vetoed, or
// a mid-stream retry (B-12) — and every consumer must drop that message. Value:
// {"message_id": <the repudiated messageId>}.
const DiscardEventName = "aura.discard"

// redactedReasoningDelta is the placeholder the translator substitutes for a real
// chain-of-thought delta when showReasoning is false (the default privacy posture).
// A consumer that opts in (Telegram's AURA_TELEGRAM_SHOW_REASONING) receives the real
// delta instead so it can render the live CoT.
const redactedReasoningDelta = "[reasoning redacted]"

// emptyToolResult stands in for a tool result that carried no content. AG-UI requires
// TOOL_CALL_RESULT content, and a frame that fails validation is dropped on the wire, so
// the call stayed in the chat without its result (measured 2026-10-05: a WhatsApp
// list_chats that found nothing). The model still sees the empty result.
const emptyToolResult = "(empty result)"

func toolResultContent(preview string) string {
	if preview == "" {
		return emptyToolResult
	}
	return preview
}

// artifactEventName is the package-internal alias kept so the existing translator
// body + its golden tests read unchanged after exporting the canonical name.
const artifactEventName = ArtifactEventName

// Translate maps Aura's per-token *agent.Event stream onto a valid AG-UI
// events.Event sequence. It is a PURE function (no I/O, no goroutines): RUN_STARTED
// first, RUN_FINISHED(success) last, with a chunk-coalescing text-message state
// machine in between. idgen owns id minting so every emitted messageId/toolCallId
// is non-empty (both are Validate()-required by the SDK).
//
// Run-boundary policy (locked OQ1 a): the real (*LlmAgent).Run streams per-token
// chunk Events AND a final Event carrying the full answer + FinishReason. We stream
// the deltas (one TEXT_MESSAGE_CONTENT per non-empty delta) and treat the final
// Event as END-only — its Content is NOT re-emitted as a CONTENT (no double-stream);
// its usage StateDelta becomes a STATE_DELTA event.
//
// showReasoning controls the REASONING_MESSAGE_CONTENT payload: false (the default
// privacy posture) substitutes redactedReasoningDelta; true passes the real CoT delta
// through so an opted-in consumer (Telegram's live 💭 window) can display it. The
// REASONING_* lifecycle envelope is emitted either way — only the delta text differs.
func Translate(threadID, runID string, idgen IDGenerator, seq iter.Seq2[*agent.Event, error], showReasoning bool) iter.Seq2[events.Event, error] {
	return func(yield func(events.Event, error) bool) {
		var eventTime time.Time
		emit := yield
		yield = func(frame events.Event, err error) bool {
			// SDK constructors use now; replay must retain the original execution clock.
			if frame != nil && !eventTime.IsZero() {
				frame.SetTimestamp(eventTime.UnixMilli())
			}
			return emit(frame, err)
		}
		if !yield(events.NewRunStartedEvent(threadID, runID), nil) {
			return
		}
		st := textRunState{idgen: idgen}
		rs := reasoningRunState{idgen: idgen, threadID: threadID, runID: runID, showReasoning: showReasoning}
		textStreamed := false
		// closeRuns ends BOTH open runs (reasoning before text is irrelevant since
		// they never coexist) so any interruption — tool/state/final/pause/error —
		// drains a dangling reasoning OR text run before the next family opens.
		closeRuns := func() bool { return rs.close(yield) && st.close(yield) }
		// text_response and forced synthesis carry their answer only on the terminal
		// Event. Content-stop carries the same full answer after streamed deltas, so
		// emit the terminal payload only when this answer round has streamed none.
		emitTerminalFallback := func(ev *agent.Event) bool {
			if textStreamed || ev.LLMResponse == nil || ev.LLMResponse.FinishReason == "" || ev.LLMResponse.Content == "" {
				return true
			}
			if !rs.close(yield) || !st.content(yield, ev.LLMResponse.Content) {
				return false
			}
			textStreamed = true
			return true
		}
		// A round raises its pauses back to back (agent emitPauses), and each must be read for
		// the runner to persist it: stopping at the first left a second send_email's draft with
		// no pause and no place in history (measured 2026-11-27). The run ends with them all at
		// the first event that is not one, or at the end of the stream.
		var interrupts []types.Interrupt
		for ev, err := range seq {
			if err != nil {
				if !closeRuns() {
					return
				}
				yield(events.NewRunErrorEvent(runErrorMessage(err)), nil)
				return
			}
			if ev == nil {
				continue
			}
			if len(interrupts) > 0 && ev.Actions.AwaitingInput == nil {
				break
			}
			eventTime = ev.Timestamp

			// A repudiation (Actions.DiscardStreamed: a vetoed content-stop, a
			// mid-stream retry) makes the prose this round streamed stale. Close the
			// runs, name the message so the cockpit and Telegram drop it, and forget
			// it was streamed: measured live 2026-08-30 (amendment #191), two vetoed
			// drafts coalesced into one TEXT_MESSAGE and the synthesized answer that
			// followed was suppressed as END-only, so the user saw the drafts and
			// never the answer the database holds.
			if ev.Actions.DiscardStreamed {
				if !closeRuns() {
					return
				}
				if id := st.lastMsgID; textStreamed && id != "" {
					if !yield(events.NewCustomEvent(DiscardEventName, events.WithValue(map[string]any{"message_id": id})), nil) {
						return
					}
				}
				textStreamed = false
				continue
			}

			// A pause closes any open run; the run then ends with an interrupt outcome and no
			// trailing success RUN_FINISHED.
			if ai := ev.Actions.AwaitingInput; ai != nil {
				if len(interrupts) == 0 && !closeRuns() {
					return
				}
				interrupts = append(interrupts, interruptFrom(ai))
				continue
			}

			// Tool lifecycle interrupts an open run first.
			if ti := ev.Actions.ToolInvocation; ti != nil {
				if !closeRuns() {
					return
				}
				textStreamed = false
				if !emitToolInvocation(yield, idgen, ti) {
					return
				}
				// The tool-RESULT event (ToolInvocationEnd) also carries the additive CUSTOM
				// payloads the Meta lift / display normalizer attached to the SAME event
				// (Actions.ArtifactDelta / Actions.Display, llm_agent_events.go). Emit them
				// right after the TOOL_CALL_END/RESULT, correlated by tool_call_id — this
				// branch `continue`s, so the standalone artifact/display branches below are
				// unreachable for a tool result and would otherwise drop them on the live
				// SSE. A Start event carries neither, so this is a no-op there; the
				// standalone branches remain the path for a payload on its own event.
				if !emitToolResultCustom(yield, ev) {
					return
				}
				continue
			}

			// A tool-result PREVIEW overloads LLMResponse.Content but is identified by
			// the tool_call_id marker in StateDelta (Pitfall 2): it is a TOOL_CALL_RESULT,
			// NEVER assistant prose. Checked BEFORE the prose branch.
			if callID, ok := toolResultCallID(ev); ok {
				if !closeRuns() {
					return
				}
				textStreamed = false
				preview := ""
				if ev.LLMResponse != nil {
					preview = ev.LLMResponse.Content
				}
				if !yield(events.NewToolCallResultEvent(idgen.NewToolResultID(callID), callID, toolResultContent(preview)), nil) {
					return
				}
				continue
			}

			// An artifact delta (send_file via the toolResultEvent Meta→ArtifactDelta
			// lift, Plan 13-02) closes any open run and yields ONE dedicated CUSTOM
			// AG-UI event carrying the descriptor — channel-agnostic (D-06), each
			// channel renders or ignores it. Slotted before the generic STATE_DELTA
			// branch; an artifact Event carries no StateDelta, so the order only
			// documents precedence. Additive: a nil/empty ArtifactDelta falls through.
			if len(ev.Actions.ArtifactDelta) > 0 {
				if !closeRuns() {
					return
				}
				textStreamed = false
				if !yield(events.NewCustomEvent(artifactEventName, events.WithValue(ev.Actions.ArtifactDelta)), nil) {
					return
				}
				continue
			}

			// A typed-display payload (the display normalizer recognized a tool result,
			// Phase 26) closes any open run and yields ONE dedicated aura.display CUSTOM
			// event carrying the Payload — the additive twin of the artifact branch
			// above (D-PROTO). Slotted beside it; a Display Event carries no StateDelta,
			// so the order only documents precedence. Additive: a nil Display falls
			// through, leaving the existing stream unchanged.
			if payload := eventDisplay(ev); payload != nil {
				if !closeRuns() {
					return
				}
				textStreamed = false
				if !yield(events.NewCustomEvent(DisplayEventName, events.WithValue(payload)), nil) {
					return
				}
				continue
			}

			// A drained mid-turn steer (amendment #132, STEER-03) closes any open
			// run and yields ONE aura.steer CUSTOM event carrying the SteerDelta
			// payload — the additive twin of the artifact/display branches above.
			// Slotted before the generic STATE_DELTA branch for the same
			// precedence reason. Additive: a nil SteerDelta falls through.
			if ev.Actions.SteerDelta != nil {
				if !closeRuns() {
					return
				}
				textStreamed = false
				if !yield(events.NewCustomEvent(SteerEventName, events.WithValue(ev.Actions.SteerDelta)), nil) {
					return
				}
				continue
			}

			// A non-tool_call_id StateDelta (usage/cost/termination) interrupts the
			// open run and maps to STATE_DELTA over SORTED keys (deterministic).
			if len(ev.Actions.StateDelta) > 0 {
				if !emitTerminalFallback(ev) {
					return
				}
				if !closeRuns() {
					return
				}
				if !yield(events.NewStateDeltaEvent(stateDeltaOps(ev.Actions.StateDelta)), nil) {
					return
				}
				textStreamed = false
				continue
			}

			if ev.LLMResponse == nil {
				continue
			}
			// The final Event carries the full answer + FinishReason: close the run as
			// END-only, do NOT re-emit its Content (OQ1 policy a).
			if ev.LLMResponse.FinishReason != "" {
				if !emitTerminalFallback(ev) {
					return
				}
				if !closeRuns() {
					return
				}
				continue
			}
			// A reasoning delta (CoT, stream-only): open START on the first non-empty
			// delta, CONTENT per non-empty delta, skip empty deltas. Reasoning and
			// Content are mutually exclusive on one Event (Plan 12-05), so this is
			// checked alongside the Content branch. A reasoning delta never opens a
			// text run, so reasoning fully precedes any following text (interleave-
			// before-text emerges from the close-on-other-family rule below).
			if ev.LLMResponse.Reasoning != "" {
				reasoningtrace.Record("agui_received_agent_reasoning", map[string]any{
					"thread_id":       threadID,
					"run_id":          runID,
					"request_id":      ev.RequestID.String(),
					"agent_thread_id": ev.ThreadID,
					"chars":           reasoningtrace.RuneLen(ev.LLMResponse.Reasoning),
					"redacted":        !showReasoning,
				})
				if !st.close(yield) {
					return
				}
				if !rs.content(yield, ev.LLMResponse.Reasoning) {
					return
				}
				continue
			}
			// A streamed chunk delta: open START on the first non-empty delta, CONTENT
			// per non-empty delta, skip empty deltas (Validate rejects empty deltas).
			// Opening text first closes any open reasoning run so reasoning always
			// fully precedes text (interleave-before-text).
			if ev.LLMResponse.Content != "" {
				if !rs.close(yield) {
					return
				}
				if !st.content(yield, ev.LLMResponse.Content) {
					return
				}
				textStreamed = true
			}
		}
		if len(interrupts) > 0 {
			yield(events.NewRunFinishedEventWithOptions(threadID, runID, events.WithInterruptOutcome(interrupts)), nil)
			return
		}
		if !closeRuns() {
			return
		}
		yield(events.NewRunFinishedEventWithOptions(threadID, runID, events.WithSuccessOutcome()), nil)
	}
}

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

// emitToolInvocation maps a ToolInvocation lifecycle Event onto AG-UI tool events:
// start → TOOL_CALL_START (+ TOOL_CALL_ARGS when Arguments != ""); end →
// TOOL_CALL_END + TOOL_CALL_RESULT, + the outcome of a call that did not succeed or did not run.
func emitToolInvocation(yield func(events.Event, error) bool, idgen IDGenerator, ti *agent.ToolInvocation) bool {
	switch ti.Event {
	case agent.ToolInvocationStart:
		if !yield(events.NewToolCallStartEvent(ti.ToolCallID, ti.ToolName), nil) {
			return false
		}
		if ti.Arguments != "" {
			if !yield(events.NewToolCallArgsEvent(ti.ToolCallID, ti.Arguments), nil) {
				return false
			}
		}
	case agent.ToolInvocationEnd:
		if !yield(events.NewToolCallEndEvent(ti.ToolCallID), nil) {
			return false
		}
		if !yield(events.NewToolCallResultEvent(idgen.NewToolResultID(ti.ToolCallID), ti.ToolCallID, toolResultContent(ti.ResultPreview)), nil) {
			return false
		}
		if outcome := toolOutcome(ti); outcome != "" {
			return yield(events.NewCustomEvent(ToolOutcomeEventName, events.WithValue(map[string]any{
				"tool_call_id": ti.ToolCallID, "outcome": outcome,
			})), nil)
		}
	}
	return true
}

func toolOutcome(ti *agent.ToolInvocation) string {
	switch {
	case ti.Held:
		return "held"
	case ti.Status != "error":
		return ""
	case ti.Refused:
		return "refused"
	default:
		return "error"
	}
}

// emitToolResultCustom emits the additive CUSTOM events (artifact descriptor, typed
// display) that ride a tool-result Event alongside its TOOL_CALL_RESULT. They share
// the event with the tool_call_id marker + ToolInvocation, so the tool-lifecycle
// branch must emit them inline — the standalone artifact/display branches are
// unreachable for a tool result. A nil/empty payload is skipped, so a Start event or
// a plain result is a no-op. Returns false only when the consumer stops the stream.
func emitToolResultCustom(yield func(events.Event, error) bool, ev *agent.Event) bool {
	if len(ev.Actions.ArtifactDelta) > 0 {
		if !yield(events.NewCustomEvent(artifactEventName, events.WithValue(ev.Actions.ArtifactDelta)), nil) {
			return false
		}
	}
	if payload := eventDisplay(ev); payload != nil {
		if !yield(events.NewCustomEvent(DisplayEventName, events.WithValue(payload)), nil) {
			return false
		}
	}
	// The MCP Apps descriptor has NO standalone branch beside the artifact and
	// display ones below, and that asymmetry is deliberate: it is lifted only in
	// toolResultEvent, which always carries a ToolInvocation, so a standalone
	// branch would be a path nothing can reach.
	if len(ev.Actions.ViewDelta) > 0 {
		if !yield(events.NewCustomEvent(ViewEventName, events.WithValue(ev.Actions.ViewDelta)), nil) {
			return false
		}
	}
	return true
}

// toolResultCallID reports the tool_call_id marker an Aura tool-result preview
// stamps into Actions.StateDelta (Pitfall 2). Such Events carry their text in
// LLMResponse.Content with no FinishReason — the marker is the only disambiguator
// from a streamed assistant chunk.
func toolResultCallID(ev *agent.Event) (string, bool) {
	v, ok := ev.Actions.StateDelta["tool_call_id"]
	if !ok {
		return "", false
	}
	s, _ := v.(string)
	return s, true
}

// stateDeltaOps builds a JSONPatchOperation slice over SORTED keys so a multi-key
// StateDelta serializes deterministically (map iteration order is non-deterministic
// — unstable golden compares otherwise).
func stateDeltaOps(d map[string]any) []events.JSONPatchOperation {
	keys := make([]string, 0, len(d))
	for k := range d {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ops := make([]events.JSONPatchOperation, 0, len(keys))
	for _, k := range keys {
		ops = append(ops, events.JSONPatchOperation{Op: "replace", Path: "/" + k, Value: d[k]})
	}
	return ops
}

// interruptFrom maps an AwaitingInput pause payload onto an AG-UI Interrupt, with
// a JSON-Schema ResponseSchema describing the expected resume answer.
func interruptFrom(ai *agent.AwaitingInput) types.Interrupt {
	return types.Interrupt{
		ID:             ai.ToolCallID,
		Reason:         ai.Kind,
		Message:        ai.Question,
		ToolCallID:     ai.ToolCallID,
		ResponseSchema: responseSchema(ai.Options),
	}
}

// responseSchema builds the JSON-Schema object for the resume payload. When the
// pause offered discrete options, the answer is constrained to their values; a
// free-form pause accepts any string.
func responseSchema(options []agent.PauseOption) map[string]any {
	answer := map[string]any{"type": "string"}
	if len(options) > 0 {
		enum := make([]any, len(options))
		for i, o := range options {
			enum[i] = o.Value
		}
		answer["enum"] = enum
	}
	return map[string]any{
		"type":       "object",
		"properties": map[string]any{"answer": answer},
	}
}
