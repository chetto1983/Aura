// Package telegram — HITL dispatch: the channel-side resolve/render half of an
// ask_user pause. hitlHandlesText routes a free-text answer to the Runner (via
// hitl.handleTextReply) when a pause is pending and surfaces a submit failure to the
// user; promptPendingPause renders the next FIFO pause; hitlFor builds the per-chat
// HITL surface whose resume drives the continuation turn through the channel fanout.
// Split out of bot_dispatch.go (no-god-class cap).
package telegram

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/runner"
)

// hitlHandlesText routes a free-text message to HITL when a pause is pending for
// the chat. It returns true when HITL consumed the message (a pending answer), so
// the caller does NOT also drive an ordinary turn. With no pending pause it returns
// false (handleTextReply is a no-op), so an ordinary message is never stolen.
func (t *Telegram) hitlHandlesText(daemonCtx context.Context, c tele.Context, chatID int64, text string) bool {
	ctx, ok := t.hitlScope(daemonCtx, chatID)
	if !ok {
		return false
	}
	pending, err := t.deps.Resume.PendingFor(ctx, convID(chatID))
	if err != nil || len(pending) == 0 {
		return false
	}
	resumed, serr := t.hitlFor(c, chatID).handleTextReply(ctx, convID(chatID), text)
	if serr != nil {
		// The Runner submit failed: tell the user to retry instead of silently
		// swallowing the answer while the pause stays open.
		t.notifyHitlSubmitError(c, chatID, serr, hitlClosedMsg+" Se il tuo messaggio serve ancora, mandalo di nuovo.")
		return true
	}
	if !resumed {
		// The answer left a further FIFO pause unresolved (remaining>0) — render it so
		// the user is prompted for the next one rather than left silently waiting.
		t.promptPendingPause(ctx, t.sender(c), chatID)
	}
	return true
}

// hitlScope binds the chat's linked identity for a pause read or resolve, as startTurn does
// for a turn. aura.paused_states is fail-closed under RLS (migration 0089), so on the bare
// daemon context no pause is visible: a tap resolves nothing and a typed answer falls through
// to a fresh turn that re-renders the still-open question (measured live 2026-09-25). ok is
// false with no Resume seam or no linked identity, and the caller then leaves pauses alone.
func (t *Telegram) hitlScope(daemonCtx context.Context, chatID int64) (context.Context, bool) {
	if t.deps.Resume == nil {
		return daemonCtx, false
	}
	return t.scopeTurnToIdentity(daemonCtx, chatID)
}

// pauseCancelledMsg confirms a /cancel resolved a pending ask_user pause (Italian —
// the output-language directive). Distinct from the turn-cancel confirmation so the
// user knows the pause (not a running turn) was annulled.
const pauseCancelledMsg = "Richiesta annullata."

// cancelPendingPause routes a /cancel through the HITL cancel path when an ask_user
// pause is pending for the chat (M-e). It mirrors the "Annulla" button:
// SubmitAnswer(…ActionCancel) resolves the paused_states row (the Runner injects the
// terminating answers + auto-resolves the whole FIFO group), then the tracked prompt
// keyboard is disarmed so it no longer invites a tap. It returns true when it handled
// a pending pause; false (with no side effects) when nothing was pending, so the
// caller falls back to the ordinary in-flight-turn cancel. The Runner stays the sole
// writer of paused_states — the channel only reads (PendingFor) and resolves
// (SubmitAnswer).
func (t *Telegram) cancelPendingPause(daemonCtx context.Context, c tele.Context, chatID int64) bool {
	ctx, ok := t.hitlScope(daemonCtx, chatID)
	if !ok {
		return false
	}
	pending, err := t.deps.Resume.PendingFor(ctx, convID(chatID))
	if err != nil || len(pending) == 0 {
		return false
	}
	if _, serr := t.hitlFor(c, chatID).cancel(ctx, convID(chatID), pending[0].Token); serr != nil {
		t.notifyHitlSubmitError(c, chatID, serr, hitlClosedMsg)
		return true
	}
	if prompt := t.takePausePrompt(chatID); prompt != nil {
		t.disarmCallbackKeyboard(c.Bot(), prompt)
	}
	t.reply(c, pauseCancelledMsg)
	return true
}

// hitlSubmitErrorMsg is the transient notice sent when a HITL answer fails to
// register (the Runner submit errored), so the user retries instead of being left
// staring at an unanswered pause.
const hitlSubmitErrorMsg = "⚠️ Non sono riuscito a registrare la tua risposta, riprova."

// hitlBusyMsg is the notice for an answer the runner refused because a turn still holds the
// conversation (D2): the same words as the buttons' toast and the cockpit, since the card is
// still there and a retry works.
const hitlBusyMsg = busyCallbackToast + "."

// hitlClosedMsg is the notice for a question that closed while the person wrote: the cockpit answered
// it, its worker was stopped, or it expired. Another try would find it closed too.
const hitlClosedMsg = "Questa domanda non è più aperta."

// notifyHitlSubmitError tells the user their HITL answer did not register, and why when the
// conversation was busy or the question is closed, with the words the caller has for that.
// Best-effort: a failed notice is logged, never fatal to the dispatch.
func (t *Telegram) notifyHitlSubmitError(c tele.Context, chatID int64, submitErr error, closed string) {
	text := hitlSubmitErrorMsg
	switch {
	case errors.Is(submitErr, runner.ErrThreadBusy):
		text = hitlBusyMsg
	case pauseClosed(submitErr):
		text = closed
	}
	if _, err := t.sender(c).Send(tele.ChatID(chatID), text); err != nil {
		slog.Warn("telegram hitl: submit-error notice send failed", "chat", chatID, "err", err)
	}
}

// promptPendingPause renders the FIRST unresolved pause for the chat (if any) as an
// inline keyboard / ForceReply — the channel-side RENDER half of HITL, counterpart to
// the resolve half (onCallback/onText). The answer legs call it to surface the NEXT FIFO
// pause when one answer still leaves others pending, shown before or not. A nil Resume seam
// or a cancelled ctx makes it inert.
func (t *Telegram) promptPendingPause(ctx context.Context, bot botSender, chatID int64) {
	if pending := t.pendingPauses(ctx, chatID); len(pending) > 0 {
		t.claimWorkerAsk(pending[0])
		t.showClaimed(ctx, bot, chatID, pending[0])
	}
}

// promptAfterTurn is promptPendingPause for a turn that ended: it shows the pause that suspended the
// loop, and stays silent when all that waits is a worker's question the chat was already shown.
func (t *Telegram) promptAfterTurn(ctx context.Context, bot botSender, chatID int64) {
	pending := t.pendingPauses(ctx, chatID)
	if len(pending) == 0 {
		return
	}
	first := pending[0]
	if !t.claimWorkerAsk(first) && !slices.ContainsFunc(pending, func(p askuser.Pending) bool { return p.OwningWorkerID == "" }) {
		return
	}
	t.showClaimed(ctx, bot, chatID, first)
}

// pendingPauses reads the chat's open pauses, first asked first. With none, the last prompt is no
// longer one that a /cancel could disarm.
func (t *Telegram) pendingPauses(ctx context.Context, chatID int64) []askuser.Pending {
	if t.deps.Resume == nil || ctx.Err() != nil {
		return nil
	}
	pending, err := t.deps.Resume.PendingFor(ctx, convID(chatID))
	if err != nil {
		slog.Warn("telegram hitl: pending lookup failed", "chat", chatID, "err", err)
		return nil
	}
	if len(pending) == 0 {
		t.trackPausePrompt(chatID, nil)
	}
	return pending
}

// showClaimed shows a pause whose showing claimWorkerAsk gave to the caller, and gives it back when it
// is not sent.
func (t *Telegram) showClaimed(ctx context.Context, bot botSender, chatID int64, p askuser.Pending) {
	prompt := newHitl(t.deps.Resume, nil).show(ctx, bot, chatID, convID(chatID), p)
	if prompt == nil {
		t.mu.Lock()
		delete(t.workerAsks, p.Token)
		t.mu.Unlock()
		return
	}
	t.trackPausePrompt(chatID, prompt)
}

// claimWorkerAsk takes the showing of p, and reports false when a worker's question was already shown
// or is being shown. A pause of Aura's own is never claimed. A token is kept until the process ends:
// dropping the answered ones needs a reading of the open ones, which another question can overtake.
func (t *Telegram) claimWorkerAsk(p askuser.Pending) bool {
	if p.OwningWorkerID == "" {
		return true
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, shown := t.workerAsks[p.Token]; shown {
		return false
	}
	if t.workerAsks == nil {
		t.workerAsks = make(map[string]struct{})
	}
	t.workerAsks[p.Token] = struct{}{}
	return true
}

// trackPausePrompt records the last rendered pause-prompt message for a chat so a
// later /cancel can clear its inline keyboard (M-e). A nil prompt clears the entry.
func (t *Telegram) trackPausePrompt(chatID int64, prompt *tele.Message) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pausePrompts == nil {
		t.pausePrompts = make(map[int64]*tele.Message)
	}
	if prompt == nil {
		delete(t.pausePrompts, chatID)
		return
	}
	t.pausePrompts[chatID] = prompt
}

// takePausePrompt removes and returns the tracked pause-prompt message for a chat
// (nil when none is tracked). Used by the /cancel pause path to disarm the keyboard.
func (t *Telegram) takePausePrompt(chatID int64) *tele.Message {
	t.mu.Lock()
	defer t.mu.Unlock()
	prompt := t.pausePrompts[chatID]
	delete(t.pausePrompts, chatID)
	return prompt
}

// hitlFor builds a HITL surface whose resume renders the continuation turn through
// the channel's per-turn fanout on THIS chat (so a resumed answer reaches the
// user, not just the Runner). The runner seam is Deps.Resume; the resume closure
// captures the bot + chat id available only at dispatch time.
func (t *Telegram) hitlFor(c tele.Context, chatID int64) *hitl {
	sender := t.sender(c)
	messageID := 0
	if msg := c.Message(); msg != nil {
		messageID = msg.ID
	}
	resume := func(ctx context.Context, _ string) {
		// nil userMsg → a continuation turn; inboundWasVoice=false (a resume is a
		// button/text answer, never itself a voice note).
		t.startTurn(ctx, sender, chatID, messageID, nil, false,
			func() { t.sendBusy(sender, chatID) })
	}
	return newHitl(t.deps.Resume, resume)
}
