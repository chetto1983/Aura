package agui

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/events"
	"github.com/ag-ui-protocol/ag-ui/sdks/community/go/pkg/core/types"
	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/agent/display"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/mailfollow"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// displaySnapshotEvent is a display-aware MESSAGES_SNAPSHOT (D-06). It marshals BYTE-
// COMPATIBLY with events.MessagesSnapshotEvent ({"type":"MESSAGES_SNAPSHOT","messages":
// [...]}) but each tool-call entry additionally carries the re-derived `display`
// payload the cockpit replay reads (sseAdapter_snapshot.ts toolCallsFromSnapshot reads
// `call.display`). The SDK types.ToolCall has no display field, so the projection uses
// these local mirror structs rather than forking the SDK type.
type displaySnapshotEvent struct {
	Type     events.EventType         `json:"type"`
	Messages []displaySnapshotMessage `json:"messages"`
	// FirstSeq, Earlier and Later are the place of a part in its chat (server_history_part.go), absent from the
	// answer without parameters.
	FirstSeq *int  `json:"firstSeq,omitempty"`
	Earlier  *bool `json:"earlier,omitempty"`
	Later    bool  `json:"later,omitempty"`
}

// displaySnapshotMessage mirrors events.Message's wire shape (id/role/content/
// toolCallId) with display-aware tool calls. Reasoning + ReasoningDurationMs are
// the amendment #91 (fix-plan 1.12) display-rehydration fields, set only on
// assistant answer messages whose persisted turn carries CoT (omitted otherwise —
// the wire is byte-unchanged for reasoning-less threads). Camel casing follows the
// SDK convention already used by toolCallId/toolCalls; the cockpit
// snapshotToThreadMessages maps them onto the {type:'reasoning'} part (RS-07).
type displaySnapshotMessage struct {
	ID string `json:"id"`
	// ParentID is the message this one continues, null at a root (server_display_tree.go).
	ParentID   *string    `json:"parentId"`
	Role       types.Role `json:"role"`
	Content    string     `json:"content,omitempty"`
	ToolCallID string     `json:"toolCallId,omitempty"`
	IsError    bool       `json:"isError,omitempty"`
	Refused    bool       `json:"refused,omitempty"`
	// Held marks the result of a call that never ran: held behind a parked one, or a parked call
	// that expired, was cancelled or was not run.
	Held bool `json:"held,omitempty"`
	// OutcomeUnknown marks the result of a parked call that may have run but whose result never
	// landed (toolapprovals' unknown). It is a failure too; the cockpit shows it interrupted.
	OutcomeUnknown bool `json:"outcomeUnknown,omitempty"`
	// Interrupted is the reason code of an assistant turn written for a round that ended with no
	// answer (migration 0164). Content still carries the English the model reads, the fallback
	// for a cockpit that does not know the code.
	Interrupted  conversations.InterruptedReason `json:"interrupted,omitempty"`
	WorkerReport bool                            `json:"workerReport,omitempty"`
	// Record marks a message Aura wrote by herself: the cockpit offers no Regenerate under it.
	Record bool `json:"record,omitempty"`
	// Undelivered names the channel the record's push failed on.
	Undelivered string `json:"undelivered,omitempty"`
	// Follows is what a sweep of followed mail told, which the cockpit draws in place of Content.
	Follows             []mailfollow.Told         `json:"follows,omitempty"`
	ToolCalls           []displaySnapshotToolCall `json:"toolCalls,omitempty"`
	Reasoning           string                    `json:"reasoning,omitempty"`
	ReasoningDurationMs int64                     `json:"reasoningDurationMs,omitempty"`
	// AttachmentIDs are the assets this user turn was sent with (migration 0116). Absent
	// on every other role, and on user turns that predate the column — which is what
	// lets the cockpit keep its old positional fold as the fallback for those alone.
	AttachmentIDs []string `json:"attachmentIds,omitempty"`
	// CreatedAt is when the message was written (RFC 3339), absent from the answer without parameters.
	CreatedAt string `json:"createdAt,omitempty"`
	// seq is the persisted turn behind the message (DisplayTurn.SourceSeq), 0 for a result the
	// repair synthesized. The display-only reads address it to merge their rows. The wire id is
	// the message's place, which differs from seq for a message the repair moved.
	seq int
	// at is what CreatedAt says, zero for a result the repair synthesized.
	at time.Time
	// callSeq is, for a tool message, the seq of the assistant turn whose call it answers, 0 when
	// none is drawn. Call ids repeat across rounds, so a parked call is matched by both (D20).
	callSeq int
	// told is what the turn's text gives as Follows, once the turn is known to be a record.
	told []mailfollow.Told
	// recoveryPlaceholder marks the result the repair invented for a call with none
	// (conversations.RecoveryToolResultContent). It never reaches the wire.
	recoveryPlaceholder bool
}

// displaySnapshotToolCall mirrors types.ToolCall (id/type/function) plus the additive
// re-derived Display (D-06). A nil Display omits the key, so a tool the normalizer did
// not recognize replays its raw card identically to live (D-FALLBACK).
type displaySnapshotToolCall struct {
	ID       string             `json:"id"`
	Type     string             `json:"type"`
	Function types.FunctionCall `json:"function"`
	Display  *display.Payload   `json:"display,omitempty"`
	MCPView  map[string]any     `json:"mcpView,omitempty"`
	// AwaitingInput marks a call whose turn is paused on a pending answer (markAwaitingInput).
	AwaitingInput bool `json:"awaitingInput,omitempty"`
	// Parked marks a call parked for the operator's approval, whatever its state since
	// (markParkedCalls).
	Parked bool `json:"parked,omitempty"`
	// Edits are the texts the operator changed before accepting the call (markParkedCalls).
	Edits []messageEdit `json:"edits,omitempty"`
}

// projectDisplaySnapshotWithFacts builds the display-aware MESSAGES_SNAPSHOT (D-06): it re-runs
// the SAME display normalizer over each persisted tool-result turn and attaches the
// re-derived payload to the matching assistant tool-call entry by tool_call_id, so a
// reopened thread renders typed displays identically to live ("one normalizer for live
// + replay"). Sources are numbered per turn, as the live run numbered them.
//
// The thread's rows add the rest: the ledger's end rows (facts: MCP displays and each
// call's outcome) and the calls the operator refused by declining their card, keyed by
// their turn (D20). The turns keep their place in the conversation tree, which becomes each
// message's id and parentId.
func projectDisplaySnapshotWithFacts(turns []conversations.DisplayTurn, conversationID string, facts []toolinvocations.Event, closed map[toolapprovals.CallKey]toolapprovals.Status) displaySnapshotEvent {
	hist := conversations.DisplayMessages(turns)
	raw := rawToolResults(hist, conversationID, facts)
	displays := rederiveDisplaysWithFacts(turns, conversationID, facts, raw)
	views := replayMCPViews(hist, conversationID, facts)
	outcomes := callOutcomes(hist, conversationID, facts)
	recoveryResults := make(map[string]string)
	for _, m := range hist {
		for _, call := range m.ToolCalls {
			recoveryResults[call.ID] = conversations.RecoveryToolResultContent(call)
		}
	}
	bySeq := make(map[int]conversations.DisplayTurn, len(turns))
	for _, turn := range turns {
		if turn.Seq > 0 {
			bySeq[turn.Seq] = turn
		}
	}
	msgs := make([]displaySnapshotMessage, 0, len(hist))
	for _, turn := range turns {
		m := turn.Message
		recovery, knownCall := recoveryResults[m.ToolCallID]
		isTool := m.Role == llm.RoleTool
		placeholder := isTool && knownCall && m.Content == recovery
		outcome := outcomes[m.ToolCallID]
		if placeholder && outcome == (callOutcome{}) {
			// Nobody recorded how it ended: a crash, or a Stop whose end row is still to come.
			outcome = callOutcome{failed: true, unknown: true}
		}
		content := snapshotContent(m)
		callSeq, neverRan := 0, false
		if isTool {
			content = shownToolResult(m, raw)
			callSeq = answeredTurn(turn, bySeq)
			if status, ok := closed[toolapprovals.CallKey{AssistantSeq: callSeq, ToolCallID: m.ToolCallID}]; ok {
				outcome, neverRan = closedOutcome(status, outcome)
			}
		}
		msgs = append(msgs, displaySnapshotMessage{
			ID:                  snapshotID(turn),
			ParentID:            snapshotParentID(turn),
			seq:                 turn.SourceSeq(),
			at:                  turn.CreatedAt,
			callSeq:             callSeq,
			Role:                types.Role(m.Role),
			Content:             content,
			ToolCallID:          m.ToolCallID,
			IsError:             placeholder || isTool && outcome.failed,
			Refused:             isTool && outcome.refused,
			Held:                neverRan,
			OutcomeUnknown:      isTool && outcome.unknown,
			ToolCalls:           projectDisplayToolCalls(m.ToolCalls, displays, views),
			Undelivered:         undeliveredOn(m),
			told:                toldFollows(m),
			recoveryPlaceholder: placeholder,
		})
	}
	return displaySnapshotEvent{Type: events.EventTypeMessagesSnapshot, Messages: msgs}
}

// answeredTurn is the seq of the assistant turn whose call the tool message t answers: its
// nearest ancestor that made the call. A result the repair synthesized hangs from that turn; a
// real one may follow its siblings' results. 0 when no drawn ancestor made it. A parent precedes
// its child, so a pointer that does not go back is damaged and ends the walk.
func answeredTurn(t conversations.DisplayTurn, bySeq map[int]conversations.DisplayTurn) int {
	for seq, child := t.ParentSeq, t.Seq; seq > 0 && (child == 0 || seq < child); {
		parent, ok := bySeq[seq]
		if !ok {
			return 0
		}
		if parent.Message.Role == llm.RoleAssistant && slices.ContainsFunc(parent.Message.ToolCalls, func(c llm.ToolCall) bool {
			return c.ID == t.Message.ToolCallID
		}) {
			return seq
		}
		seq, child = parent.ParentSeq, seq
	}
	return 0
}

// closedOutcome is how a parked call that ended without completing replays, over what its ledger
// row recorded. A decline is the operator's refusal. A call that expired, was cancelled or was not
// run never ran, unless its row already says it was refused (a hook's veto of an accept, D22). An
// unknown one may have run, so it reads as a failure, never as completed.
func closedOutcome(status toolapprovals.Status, recorded callOutcome) (callOutcome, bool) {
	switch {
	case status == toolapprovals.StatusDeclined:
		return callOutcome{failed: true, refused: true}, false
	case status == toolapprovals.StatusUnknown:
		return callOutcome{failed: true, unknown: true}, false
	case recorded.refused:
		return recorded, false
	default:
		return callOutcome{}, true
	}
}

// callOutcome is what a reload knows of a call that did not succeed: failed when its end
// row says status 'error', refused when that row carries the gateway's deny verdict
// (recordDenyFact's row, or the runner's own stamped one), or when the operator declined
// its card. A refused call is failed too, as it is live. unknown is a parked call that may
// have run with no result recorded, a call stopped while it ran (status 'canceled'), or one with
// no end row at all.
type callOutcome struct{ failed, refused, unknown bool }

// callOutcomes reads each call's outcome from its end row (spec 2026-10-12, finding 4). Like
// matchingEndFacts it decorates only an id it can pin to one call. An id carried by two tool
// messages, or by two end rows (the ledger takes one per call and request), repeats across
// turns, and gets nothing.
func callOutcomes(hist []llm.Message, conversationID string, facts []toolinvocations.Event) map[string]callOutcome {
	results := make(map[string]int)
	for _, m := range hist {
		if m.Role == llm.RoleTool {
			results[m.ToolCallID]++
		}
	}
	ends := make(map[string]int)
	out := make(map[string]callOutcome)
	for _, fact := range facts {
		if fact.ConversationID != conversationID || fact.Event != toolinvocations.EventEnd {
			continue
		}
		ends[fact.ToolCallID]++
		switch fact.Status {
		case toolinvocations.StatusError:
			out[fact.ToolCallID] = callOutcome{failed: true, refused: fact.Meta["gateway_verdict"] == string(gateway.Deny)}
		case toolinvocations.StatusCanceled:
			out[fact.ToolCallID] = callOutcome{failed: true, unknown: true}
		}
	}
	for id := range out {
		if results[id] > 1 || ends[id] > 1 {
			delete(out, id)
		}
	}
	return out
}

func snapshotContent(m llm.Message) string {
	switch m.Role {
	case llm.RoleUser:
		return stripAuraContextEnvelope(m.Content)
	case llm.RoleAssistant:
		text, _ := displayRecord(m.Content)
		return text
	case llm.RoleTool:
		return agent.PlainToolOutput(m.Content)
	default:
		return m.Content
	}
}

func stripAuraContextEnvelope(content string) string {
	marker, markerLen := userMessageMarker(content)
	if marker < 0 {
		return content
	}
	if !isAuraContextEnvelope(content[:marker]) {
		return content
	}
	return content[marker+markerLen:]
}

func userMessageMarker(content string) (int, int) {
	for _, marker := range []string{"User message:\n", "User message:\r\n"} {
		if idx := strings.Index(content, marker); idx >= 0 {
			return idx, len(marker)
		}
	}
	return -1, 0
}

func isAuraContextEnvelope(prefix string) bool {
	rest := prefix
	seen := false
	for {
		rest = strings.TrimLeft(rest, " \t\r\n")
		switch {
		case strings.HasPrefix(rest, `<knowledge_base trust="operator_pinned_context">`):
			next, ok := consumeAuraContextBlock(rest, "</knowledge_base>")
			if !ok {
				return false
			}
			rest = next
			seen = true
		case strings.HasPrefix(rest, `<attachments trust="untrusted_user_uploads">`):
			next, ok := consumeAuraContextBlock(rest, "</attachments>")
			if !ok {
				return false
			}
			rest = next
			seen = true
		default:
			return seen && strings.TrimSpace(rest) == ""
		}
	}
}

func consumeAuraContextBlock(value, closeTag string) (string, bool) {
	_, after, ok := strings.Cut(value, closeTag)
	if !ok {
		return "", false
	}
	return after, true
}

// rederiveDisplaysWithFacts re-derives a display.Payload per recognized tool-result turn, keyed
// by tool_call_id. A RoleTool turn carries ToolCallID and, as Content, the result the model read;
// the preview the live card was derived from is the ledger's raw result when it holds this turn's,
// else that Content unframed (shownToolResult). Each turn goes on from the source list of the one
// it continues, so a branch numbers what its own run found and never what a sibling did
// (display.TurnSources, Pitfall 4 parity). A turn whose parent is not drawn goes on from the turn
// before it, as its message does.
// facts are the thread's ledger rows, which supply the inputs a preview
// alone does not carry; raw is rawToolResults over the same rows, built once per snapshot.
func rederiveDisplaysWithFacts(turns []conversations.DisplayTurn, conversationID string, facts []toolinvocations.Event, raw map[string]string) map[string]*display.Payload {
	inputs := previewInputsByCallIDWithFacts(conversations.DisplayMessages(turns), conversationID, facts)
	out := make(map[string]*display.Payload)
	last := display.NewTurnSources()
	at := map[int]display.TurnSources{0: last}
	for _, turn := range turns {
		m := turn.Message
		if parent, drawn := at[turn.ParentSeq]; drawn {
			last = parent
		}
		last = last.After(m)
		if in, found := inputs[m.ToolCallID]; found && m.Role == llm.RoleTool && in.ToolName != "" {
			last = last.Fork()
			in.ResultPreview = shownToolResult(m, raw)
			if p, ok := display.NormalizeToolPreview(in, last.List); ok {
				out[m.ToolCallID] = &p
			}
		}
		if turn.Seq > 0 {
			at[turn.Seq] = last
		}
	}
	return out
}

// previewInputsByCallID joins assistant call identity and arguments with tool results.
// This lets replay call the same preview normalizer as the live event.
func previewInputsByCallID(hist []llm.Message) map[string]display.PreviewInput {
	return previewInputsByCallIDWithFacts(hist, "", nil)
}

func previewInputsByCallIDWithFacts(hist []llm.Message, conversationID string, facts []toolinvocations.Event) map[string]display.PreviewInput {
	inputs := make(map[string]display.PreviewInput)
	for i := range hist {
		for _, c := range hist[i].ToolCalls {
			if c.ID != "" {
				inputs[c.ID] = display.PreviewInput{
					ToolCallID: c.ID, ToolName: c.Function.Name,
					Arguments: c.Function.Arguments,
				}
			}
		}
	}
	for i := range hist {
		m := hist[i]
		if m.Role != llm.RoleTool || m.ToolCallID == "" {
			continue
		}
		in, found := inputs[m.ToolCallID]
		if !found {
			continue
		}
		in.ResultPreview = m.Content
		inputs[m.ToolCallID] = in
	}
	for id, fact := range matchingEndFacts(inputs, conversationID, facts) {
		in := inputs[id]
		in.TrustedMCP = display.TrustedMCPFromMeta(fact.Meta, in.ToolName)
		inputs[id] = in
	}
	return inputs
}

// A ledger decoration is usable only when one successful end fact belongs to
// the owned conversation and matches the persisted call and model-facing result.
func matchingEndFacts(inputs map[string]display.PreviewInput, conversationID string, facts []toolinvocations.Event) map[string]toolinvocations.Event {
	endFacts := make(map[string]toolinvocations.Event)
	duplicate := make(map[string]bool)
	for _, fact := range facts {
		if fact.ConversationID != conversationID || fact.Event != toolinvocations.EventEnd {
			continue
		}
		if _, seen := endFacts[fact.ToolCallID]; seen {
			duplicate[fact.ToolCallID] = true
		}
		endFacts[fact.ToolCallID] = fact
	}
	verified := make(map[string]toolinvocations.Event)
	for id, fact := range endFacts {
		in, ok := inputs[id]
		if !ok || duplicate[id] || fact.Status != "ok" || fact.ToolName != in.ToolName || !matchingPreview(fact, in.ResultPreview) {
			continue
		}
		verified[id] = fact
	}
	return verified
}

// The append-only ledger caps and redacts its preview independently of the
// conversation. New host-owned result facts carry a digest of the original
// model-facing result so replay matching still works beyond the 2 KiB ledger
// cap, even when prompt rendering scrubbed a control marker from the raw result.
// stored is that model-facing result as the turn persisted it; the ledger's own
// preview is the raw one.
func matchingPreview(fact toolinvocations.Event, stored string) bool {
	if raw, present := fact.Meta["aura_display_preview_sha256"]; present {
		digest, ok := raw.(string)
		if !ok || len(digest) != 64 {
			return false
		}
		sum := sha256.Sum256([]byte(stored))
		actual := hex.EncodeToString(sum[:])
		return subtle.ConstantTimeCompare([]byte(digest), []byte(actual)) == 1
	}
	return fact.ResultPreview == agent.PlainToolOutput(stored)
}

// Rehydrate a host-owned MCP Apps descriptor beside the read card. The view
// document itself is still fetched from the sandbox route and can be unavailable
// if the mount has gone away; the snapshot never persists or serves that HTML.
func replayMCPViews(hist []llm.Message, conversationID string, facts []toolinvocations.Event) map[string]map[string]any {
	inputs := previewInputsByCallID(hist)
	out := make(map[string]map[string]any)
	for id, fact := range matchingEndFacts(inputs, conversationID, facts) {
		meta, ok := fact.Meta["mcp_view"].(map[string]any)
		if !ok {
			continue
		}
		server, serverOK := meta["server"].(string)
		uri, uriOK := meta["resource_uri"].(string)
		if !serverOK || server == "" || !uriOK || !strings.HasPrefix(uri, "ui://") || len(uri) > 2048 {
			continue
		}
		view := map[string]any{"server": server, "resource_uri": uri,
			"tool_call_id": id, "tool_name": inputs[id].ToolName}
		if json.Valid([]byte(inputs[id].Arguments)) {
			view["arguments"] = json.RawMessage(inputs[id].Arguments)
		}
		if content, ok := meta["text_content"].(string); ok && len(content) <= 512<<10 {
			view["text_content"] = content
		}
		if structured, exists := meta["structured_content"]; exists {
			if raw, err := json.Marshal(structured); err == nil && len(raw) <= 512<<10 {
				view["structured_content"] = structured
			}
		}
		out[id] = view
	}
	return out
}

// projectDisplayToolCalls maps the persisted tool calls onto the display-aware shape,
// attaching the re-derived display (when the matching result turn was recognized).
// Returns nil for an empty input so the omitempty toolCalls key is absent on non-tool
// turns.
func projectDisplayToolCalls(calls []llm.ToolCall, displays map[string]*display.Payload, views map[string]map[string]any) []displaySnapshotToolCall {
	if len(calls) == 0 {
		return nil
	}
	out := make([]displaySnapshotToolCall, 0, len(calls))
	for _, c := range calls {
		out = append(out, displaySnapshotToolCall{
			ID:   c.ID,
			Type: c.Type,
			Function: types.FunctionCall{
				Name:      c.Function.Name,
				Arguments: c.Function.Arguments,
			},
			Display: displays[c.ID],
			MCPView: views[c.ID],
		})
	}
	return out
}
