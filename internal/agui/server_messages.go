package agui

// GET /threads/{id}/messages — the persisted conversation, rebuilt for the cockpit.
//
// Extracted from server.go on touch (600-LOC cap). It is one route, but it is the route
// where every DISPLAY-ONLY decoration is merged back onto the history: the re-derived tool
// displays, the per-turn reasoning, what each user turn was sent with, and the marks of held
// calls and interrupted rounds. All of them are deliberately absent from the llm.Message
// rebuild itself, so this is the only place they meet — and each merges fail-soft, because a
// decoration that cannot be read is worth less than the thread it would otherwise take down
// with it.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/conversations"
	"github.com/chetto1983/aura/internal/toolapprovals"
	"github.com/google/uuid"
)

// handleMessages resolves the thread (404) and returns the persisted conversation as a
// MESSAGES_SNAPSHOT JSON body (one-shot read, NOT SSE — OQ2): every turn of every branch,
// each projected to an events.Message that names the message it continues. The query can ask for a part
// of it (server_history_part.go).
func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// A malformed thread id (non-UUID) is definitionally not an existing thread —
	// 404 before the store round-trip rather than a 500 from the id parse failure
	// (T-12-11; the live smoke's `does-not-exist` chokepoint).
	parsed, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.Error(w, "thread not found", http.StatusNotFound)
		return
	}
	// The canonical form: the ledger and pause rows carry it, and the snapshot compares
	// their conversation id with this one as a string.
	id := parsed.String()
	cut, err := historyCut(r.URL.Query())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	// Owner-scoped thread resolution (MUSR-01 / D-06): a foreign/absent thread is 404 before
	// the history read, so a MESSAGES_SNAPSHOT never leaks another identity's conversation.
	if _, err := s.conv.GetForIdentity(ctx, id, scopedIdentityID(ctx)); err != nil {
		if errors.Is(err, conversations.ErrConversationNotFound) {
			http.Error(w, "thread not found", http.StatusNotFound)
			return
		}
		http.Error(w, "thread lookup failed", http.StatusInternalServerError)
		return
	}
	part, err := s.loadHistoryPart(scopedCtx(ctx), id, cut)
	if err != nil {
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	span := part.Span()
	facts := s.historyFacts(scopedCtx(ctx), id, cut, part.Turns)
	w.Header().Set("Content-Type", "application/json")
	// D-06: emit the display-aware MESSAGES_SNAPSHOT — each tool-result turn re-derives
	// its DisplayPayload through the SAME normalizer the live stream uses, so a reopened
	// thread renders typed displays identically to live. The envelope is byte-compatible
	// with the SDK MESSAGES_SNAPSHOT plus the additive per-tool-call `display` key the
	// cockpit replay reads.
	snap := projectDisplaySnapshotWithFacts(part.Turns, id, facts, s.closedToolCalls(ctx, id))
	// Amendment #91 (fix-plan 1.12) display rehydration: merge the persisted per-turn
	// CoT onto the assistant answer messages so the ReasoningDrawer survives reload.
	// Fail-soft: reasoning is additive display data — a read failure degrades to a
	// drawer-less snapshot (the NULL-column posture), never a 500 for the whole thread.
	if reasonings, rerr := s.conv.ListTurnReasoning(scopedCtx(ctx), id, span); rerr != nil {
		warnSnapshotRead("agui: list turn reasoning (serving snapshot without it)", id, rerr)
	} else {
		attachTurnReasoning(&snap, reasonings)
	}
	// Migration 0116: what each user turn was actually sent with. Fail-soft for the same
	// reason reasoning is — it is additive display data, and the degrade is a transcript
	// without its attachment cards rather than a 500 for the whole thread.
	if attached, aErr := s.conv.ListTurnAttachments(scopedCtx(ctx), id, span); aErr != nil {
		warnSnapshotRead("agui: list turn attachments (serving snapshot without them)", id, aErr)
	} else {
		attachTurnAttachments(&snap, attached)
	}
	// Migration 0126: each agent file back on the call that delivered it. Fail-soft too.
	if s.assets != nil {
		if files, fErr := s.assets.ListForThread(ctx, scopedIdentityID(ctx), id); fErr != nil {
			warnSnapshotRead("agui: list thread assets (serving snapshot without artifact cards)", id, fErr)
		} else {
			attachToolArtifacts(&snap, files)
		}
	}
	// Migration 0163: the calls that never ran. Fail-soft like the rest: without it such a
	// call reads as the result it is stored as.
	if held, hErr := s.conv.ListHeldToolTurns(scopedCtx(ctx), id, span); hErr != nil {
		warnSnapshotRead("agui: list held tool turns (serving snapshot without them)", id, hErr)
	} else {
		markHeldToolTurns(&snap, held)
	}
	// Migration 0164: why a round ended with no answer, as a code the cockpit translates.
	// Fail-soft: without it such a turn reads as the English text it is stored as.
	if interrupted, iErr := s.conv.ListInterruptedTurns(scopedCtx(ctx), id, span); iErr != nil {
		warnSnapshotRead("agui: list interrupted turns (serving snapshot without them)", id, iErr)
	} else {
		markInterruptedTurns(&snap, interrupted)
	}
	open, parked, recordsRead := s.parkedToolCalls(ctx, id)
	markAwaitingInput(&snap, s.pendingToolCalls(ctx, id, !recordsRead), open)
	markParkedCalls(&snap, parked)
	// After the reasoning merge: a placeholder is an empty answer with no reasoning (D6).
	hideMessages(&snap, regeneratePlaceholder)
	if cut != nil {
		snap.showPart(part)
	}
	if err := json.NewEncoder(w).Encode(snap); err != nil {
		slog.Warn("agui: encode messages snapshot", "err", err)
	}
}

// ToolApprovalCalls reads the records of parked calls: a thread's, with their state, keyed by their
// turn (D20), the headings of pending cards by pause token, and the whole texts of a message that
// waits. *toolapprovals.Store satisfies it.
type ToolApprovalCalls interface {
	Calls(ctx context.Context, ownerID, conversationID string) ([]toolapprovals.Call, error)
	Titles(ctx context.Context, ownerID string, pauseTokens []string) (map[string]toolapprovals.Heading, error)
	PendingMessage(ctx context.Context, ownerID, pauseToken string) ([]approvaltext.FieldValue, error)
	Open(ctx context.Context, ownerID, conversationID string) ([]toolapprovals.Record, error)
}

// closedToolCalls returns the parked calls of this thread that ended without completing, each
// keyed by its turn (D20) with the state it ended in. Fail-soft like the pending read: without it
// such a call replays as its answer, unmarked.
func (s *Server) closedToolCalls(ctx context.Context, threadID string) map[toolapprovals.CallKey]toolapprovals.Status {
	if s.approvals == nil {
		return nil
	}
	closed, err := s.approvals.ListClosedToolApprovalCallsForIdentity(ctx, threadID, scopedIdentityID(ctx))
	if err != nil {
		warnSnapshotRead("agui: list closed approvals (serving snapshot without them)", threadID, err)
		return nil
	}
	states := make(map[toolapprovals.CallKey]toolapprovals.Status, len(closed))
	for _, c := range closed {
		states[toolapprovals.CallKey{AssistantSeq: c.AssistantSeq, ToolCallID: c.ToolCallID}] = toolapprovals.Status(c.Status)
	}
	return states
}

// parkedToolCalls returns every parked call of this thread, the open ones (pending, accepted and
// running: they wait for their card or their continuation) apart, and false when the read
// failed. Fail-soft like the pending read: without it an accepted or running call keeps the
// recovery placeholder, and no call is marked parked.
func (s *Server) parkedToolCalls(ctx context.Context, threadID string) (open map[toolapprovals.CallKey]struct{}, parked map[toolapprovals.CallKey]toolapprovals.Call, read bool) {
	if s.toolApprovalCalls == nil {
		return nil, nil, true
	}
	calls, err := s.toolApprovalCalls.Calls(ctx, scopedIdentityID(ctx), threadID)
	if err != nil {
		warnSnapshotRead("agui: list parked calls (serving snapshot without them)", threadID, err)
		return nil, nil, false
	}
	open = make(map[toolapprovals.CallKey]struct{}, len(calls))
	parked = make(map[toolapprovals.CallKey]toolapprovals.Call, len(calls))
	for _, c := range calls {
		parked[c.CallKey] = c
		if c.Open() {
			open[c.CallKey] = struct{}{}
		}
	}
	return open, parked, true
}

// warnSnapshotRead logs a failed additive read of the snapshot. The cockpit replaces its snapshot
// request when a turn ends, which cancels the reads of the one it drops: that is no fault of the
// store, so it logs nothing.
func warnSnapshotRead(msg, threadID string, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	slog.Warn(msg, "thread", threadID, "err", err)
}

// markParkedCalls flags every call parked for the operator's approval, keyed by its turn (D20), and
// puts on it what they edited: its own arguments stay the model's.
// The mark outlives the wait: a tab that reattaches to the continuation after the accepted call
// ran still tells the parked turn from the run's own rows, and keeps its text (FW1b P219).
func markParkedCalls(snap *displaySnapshotEvent, parked map[toolapprovals.CallKey]toolapprovals.Call) {
	if len(parked) == 0 {
		return
	}
	for i := range snap.Messages {
		m := &snap.Messages[i]
		for j := range m.ToolCalls {
			if call, ok := parked[toolapprovals.CallKey{AssistantSeq: m.seq, ToolCallID: m.ToolCalls[j].ID}]; ok {
				m.ToolCalls[j].Parked, m.ToolCalls[j].Edits = true, messageEdits(call.Edits)
			}
		}
	}
}

// pendingToolCalls returns the tool calls of this thread whose turn waits on a pending
// pause. Fail-soft like the rest of the additive snapshot data: without it a pending call
// keeps the recovery placeholder. A parked call's card is left out: its record keys it by its
// turn in parkedToolCalls, and its bare id would also mark the same id in an older round. When
// those records could not be read (withParked), the card's bare id marks its call after all:
// an older round's same id then shows as waiting too, which is better than the crash
// placeholder beside a card that is still up.
func (s *Server) pendingToolCalls(ctx context.Context, threadID string, withParked bool) map[string]struct{} {
	if s.approvals == nil {
		return nil
	}
	pendings, err := s.approvals.ListPendingAllForIdentity(ctx, scopedIdentityID(ctx), defaultApprovalsLimit)
	if err != nil {
		warnSnapshotRead("agui: list pending pauses (serving snapshot without them)", threadID, err)
		return nil
	}
	out := make(map[string]struct{})
	for _, p := range pendings {
		if p.ConversationID == threadID && p.ToolCallID != "" && (withParked || !approvaltext.IsToolApproval(p.ResumeContext)) {
			out[p.ToolCallID] = struct{}{}
		}
	}
	return out
}
