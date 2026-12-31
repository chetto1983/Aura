// Package telegram — this file is the HITL surface over the Runner pause backend
// (UX-02). It is RENDER-ONLY: an ask_user pause is rendered as an InlineKeyboard
// (discrete options / approval) or a ForceReply (free-text clarification); the
// button callback / reply answer is fed back to runner.SubmitAnswer, and a fresh
// runner.Turn(convID, nil) resumes the loop once nothing is unresolved. The
// channel NEVER writes paused_states — the Runner stays the sole writer
// (T-13-06-PauseHijack); HITL only reads pending via PendingFor and resolves via
// SubmitAnswer with the three-action accept/decline/cancel model.
package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/askuser"
	"github.com/chetto1983/aura/internal/messagedrafts"
	"github.com/chetto1983/aura/internal/runner"
)

// resumeRunner is the consumer-side seam over the Runner's pause surface
// (runner_resume.go). Declaring it here (not importing *runner.Runner) keeps HITL
// render-only and unit-testable, and makes the contract explicit: the channel
// reads pending and resolves via SubmitAnswer — it never touches askuser.Store.
type resumeRunner interface {
	PendingFor(ctx context.Context, convID string) ([]askuser.Pending, error)
	SubmitAnswer(ctx context.Context, token string, resp runner.ResponseInput) (runner.ResolveDirective, error)
	// A message review is resolved through its draft, never SubmitAnswer
	// (hitl_message_draft.go).
	ListMessageDrafts(ctx context.Context, conversationID string) ([]messagedrafts.Draft, error)
	ResolveMessageDraft(ctx context.Context, draftID, action string, overrides json.RawMessage) (runner.MessageDraftResolution, error)
	Location(ctx context.Context) *time.Location
}

// resumeFunc drives a continuation turn (runner.Turn(ctx, convID, nil)) after the
// pause(s) resolved. Injected so the resume is the SAME per-turn fanout path the
// channel uses for a fresh message (the composition root wires handleTurn).
type resumeFunc func(ctx context.Context, convID string)

// callbackUnique is the inline-button endpoint name the channel registers the HITL
// callback handler under (telebot routes `\f<unique>` callbacks to it).
const callbackUnique = "aura_hitl"

// callbackSep delimits the token|action|value payload carried in a button's
// callback_data. Telegram caps callback_data at 64 bytes; tokens are UUIDs (36) +
// a short action, so a discrete option's value is kept compact (its index-derived
// value, not free prose).
const callbackSep = "|"

const callbackDataMaxBytes = 64

// fitsCallback reports whether a button on the unique endpoint carrying data fits Telegram. telebot
// frames Data on the wire as "\f" + Unique + "|" + Data (processButtons, options.go), and Telegram
// caps the FRAMED payload at 64 bytes, so the budget must be checked with the framing included —
// checking Data alone is exactly what shipped BUTTON_DATA_INVALID(400) on the 19-char
// scheduled-approval endpoint this callback absorbed (fix-plan 1.7 defect B).
func fitsCallback(unique, data string) bool {
	return len("\f")+len(unique)+len(callbackSep)+len(data) <= callbackDataMaxBytes
}

// hitl renders ask_user pauses and resolves them through the Runner.
type hitl struct {
	runner resumeRunner
	resume resumeFunc
}

type callbackOutcome struct {
	action string
	// message is an answer to a message that leaves, whose buttons and toast have their own words.
	message   bool
	content   string
	submitted bool
	resumed   bool
	// outcome is the runner's ResolveDirective verdict — the channel renders it, it never
	// re-derives it (Phase A: one resolver, transports only render).
	outcome runner.ResolveOutcome
	// rerender, when set, replaces the pressed card: a review resolved, or whose state moved
	// under it.
	rerender       string
	rerenderMarkup *tele.ReplyMarkup
	// stale is a press on a pause that is no longer pending: resolved elsewhere, or expired.
	stale bool
	// busy is a press the runner refused because a turn holds the conversation (D2): the pause
	// is still pending and the same button can be pressed again.
	busy bool
}

// newHitl builds the HITL surface over the Runner pause backend + the resume
// driver.
func newHitl(r resumeRunner, resume resumeFunc) *hitl {
	return &hitl{runner: r, resume: resume}
}

// prompt renders the FIRST unresolved pause for a conversation (FIFO — the
// Runner's PendingFor order is authoritative) as an InlineKeyboard or a
// ForceReply. A conversation with no pending pause is a no-op. It returns the sent
// prompt message (nil on no-pause/send-fail) so the caller can later disarm its
// keyboard when a /cancel resolves the pause (M-e).
func (h *hitl) prompt(ctx context.Context, bot botSender, chatID int64, convID string) *tele.Message {
	pending, err := h.runner.PendingFor(ctx, convID)
	if err != nil {
		slog.Warn("telegram hitl: pending lookup failed", "conv", convID, "err", err)
		return nil
	}
	if len(pending) == 0 {
		return nil
	}
	return h.show(ctx, bot, chatID, convID, pending[0])
}

// show renders one pause, whichever it is of those that wait.
func (h *hitl) show(ctx context.Context, bot botSender, chatID int64, convID string, p askuser.Pending) *tele.Message {
	to := tele.ChatID(chatID)
	if messagedrafts.IsReviewPause(p.ResumeContext) {
		draft, ok := h.reviewDraft(ctx, convID, p)
		if !ok {
			return nil
		}
		card := renderMessageReview(draft, h.runner.Location(ctx))
		return h.send(bot, to, card.text, card.markup(p.Token))
	}
	switch p.Kind {
	case "approval":
		question, whole := localizedApprovalQuestion(p)
		markup := approvalMarkup(p.Token)
		switch {
		case !whole:
			// Telegram cut the card to fit one message, so it offers no accept: nobody can
			// approve what they cannot see. The card says the cockpit shows it whole.
			markup.InlineKeyboard = [][]tele.InlineButton{approvalDecisionRow(p.Token)[1:]}
		case len(decodeOptions(p.Options)) > 0:
			// An approval that carries options is one the gateway attached approval SCOPES to
			// (amendment #127): the operator picks how long their yes lasts, not merely whether
			// it is a yes. Without this branch the fixed Sì/No keyboard answered with an empty
			// content, which the gateway resolves to the narrowest scope — correct, but it
			// silently withheld a choice the operator had been offered. A bare approval keeps
			// the fixed keyboard.
			markup = approvalScopeMarkup(p.Token, p.Options, isMessage(p))
		}
		if isMessage(p) {
			sayMessageWords(markup)
		}
		return h.send(bot, to, question, markup)
	case "choice":
		return h.send(bot, to, p.Question, choiceMarkup(p.Token, p.Options))
	default: // clarification (free-text): force the client into a reply
		return h.send(bot, to, p.Question, &tele.ReplyMarkup{ForceReply: true})
	}
}

// send renders one prompt message with a reply markup (best-effort: a failed send
// must not wedge the turn). It returns the sent message so the caller can track it
// for a later keyboard disarm.
func (h *hitl) send(bot botSender, to tele.Recipient, text string, markup *tele.ReplyMarkup) *tele.Message {
	out, err := bot.Send(to, text, &tele.SendOptions{ReplyMarkup: markup})
	if err != nil {
		slog.Warn("telegram hitl: prompt send failed", "err", err)
		return nil
	}
	return out
}

// pauseClosed reports an answer that came to a pause no longer pending: resolved elsewhere, or expired.
func pauseClosed(err error) bool {
	return errors.Is(err, askuser.ErrPauseNotFound) || errors.Is(err, askuser.ErrPauseExpired)
}

// handleCallbackResult resolves a button press: it parses token|action|value, submits
// the answer through the Runner, and drives a resume Turn ONLY when nothing is
// unresolved AND the action was not a cancel (a cancel terminates the turn — the
// Runner already injected the terminating answers + auto-resolved). afterSubmit, when
// set, sees the outcome of a successful submit before any resume.
func (h *hitl) handleCallbackResult(
	ctx context.Context,
	data, convID string,
	afterSubmit func(callbackOutcome),
) callbackOutcome {
	token, action, value, ok := parseCallback(data)
	if !ok {
		return callbackOutcome{}
	}
	p, review := h.reviewPause(ctx, convID, token)
	out := callbackOutcome{action: action, message: isMessage(p)}
	if review {
		out = h.resolveReview(ctx, convID, p, action, value)
		if !out.submitted {
			return out
		}
		if afterSubmit != nil {
			afterSubmit(out)
		}
		if out.outcome == runner.OutcomeContinue && h.resume != nil {
			h.resume(ctx, convID)
			out.resumed = true
		}
		return out
	}
	if action == askuser.ActionAccept {
		value = h.resolveChoiceValue(ctx, convID, token, value)
	}
	out.content = value
	directive, err := h.runner.SubmitAnswer(ctx, token, runner.ResponseInput{Action: action, Content: value})
	if err != nil {
		out.stale = pauseClosed(err)
		out.busy = errors.Is(err, runner.ErrThreadBusy)
		if !out.stale && !out.busy {
			slog.Warn("telegram hitl: submit answer failed", "conv", convID, "err", err)
		}
		return out
	}
	out.submitted = true
	out.outcome = directive.Outcome
	if afterSubmit != nil {
		afterSubmit(out)
	}
	// A continuation turn is driven ONLY for OutcomeContinue. Terminated (cancel — the Runner
	// already injected the terminating answers), Pending (more FIFO pauses first), Approved and
	// Rejected (a worker-owned approval: the worker continues on its own; there is no live turn
	// here) are rendered by the caller instead.
	if directive.Outcome != runner.OutcomeContinue || h.resume == nil {
		return out
	}
	h.resume(ctx, convID)
	out.resumed = true
	return out
}

// resolveChoiceValue maps a choice button's compact option INDEX (carried in
// callback_data to stay under Telegram's 64-byte cap — embedding a long option value
// 400s BUTTON_DATA_INVALID) back to the option's full value, which is the answer the
// Runner records. A non-numeric value (an approval "yes") or a token whose pause has
// no matching option passes through unchanged, so approval/clarification are untouched.
func (h *hitl) resolveChoiceValue(ctx context.Context, convID, token, value string) string {
	idx, err := strconv.Atoi(value)
	if err != nil {
		return value
	}
	pending, err := h.runner.PendingFor(ctx, convID)
	if err != nil {
		return value
	}
	for _, p := range pending {
		if p.Token != token {
			continue
		}
		opts := decodeOptions(p.Options)
		if idx >= 0 && idx < len(opts) {
			return opts[idx].Value
		}
		break
	}
	return value
}

// localizedApprovalQuestion renders only the card the host wrote beside a parked call (FromContext),
// and whether the text shows the whole card. Ordinary and legacy pauses retain their question
// verbatim; consent verification still uses the canonical persisted value, never this
// display-only string.
func localizedApprovalQuestion(p askuser.Pending) (string, bool) {
	if p.Kind != "approval" {
		return p.Question, true
	}
	presentation, ok := approvaltext.FromContext(p.ResumeContext)
	if !ok {
		return p.Question, true
	}
	return approvaltext.RenderItalian(presentation, p.Question)
}

// handleTextReply resolves a free-text ForceReply answer: it reads the first
// pending pause and, when there is one, submits the text as an accept answer. It
// returns whether a resume was driven. With no pending pause it is a no-op
// (handled==false) so an ordinary message is not stolen by HITL.
func (h *hitl) handleTextReply(ctx context.Context, convID, text string) (resumed bool, err error) {
	pending, perr := h.runner.PendingFor(ctx, convID)
	if perr != nil || len(pending) == 0 {
		return false, nil
	}
	// A typed reply never answers a review: the text is approved as written, or edited in the
	// cockpit. Nor a tool approval: an accept runs the parked call, so it takes a button, never a
	// sentence that happens to be the next message. The caller re-renders the card.
	if messagedrafts.IsReviewPause(pending[0].ResumeContext) || approvaltext.IsToolApproval(pending[0].ResumeContext) {
		return false, nil
	}
	return h.submit(ctx, convID, pending[0].Token, askuser.ActionAccept, text)
}

// submit resolves ONE pause via the Runner (the sole paused_states writer) and drives a resume
// Turn only when the directive says Continue — the SAME rule handleCallbackResult applies, so a
// scheduled approval answered by ForceReply text behaves exactly like one answered by button. A
// submit error is returned (not just logged) so the channel can tell the user their answer did
// not register — the pause stays open, so silent swallowing would strand them.
func (h *hitl) submit(ctx context.Context, convID, token, action, content string) (resumed bool, err error) {
	directive, err := h.runner.SubmitAnswer(ctx, token, runner.ResponseInput{Action: action, Content: content})
	if err != nil {
		slog.Warn("telegram hitl: submit answer failed", "conv", convID, "err", err)
		return false, err
	}
	if directive.Outcome != runner.OutcomeContinue || h.resume == nil {
		return false, nil
	}
	h.resume(ctx, convID)
	return true, nil
}

// cancel resolves a pending pause via the Runner with ActionCancel (the same action
// the "Annulla" button submits). A cancel terminates the turn — the Runner injects
// the terminating answers and auto-resolves the whole FIFO group — so NO continuation
// Turn is driven. The submit error is returned (not swallowed) so the channel can
// tell the user their cancel did not register.
func (h *hitl) cancel(ctx context.Context, convID, token string) (resumed bool, err error) {
	return h.submit(ctx, convID, token, askuser.ActionCancel, "")
}

// approvalDecisionRow is the accept/decline pair every approval keyboard carries, on the SAME
// callback endpoint (Phase A consolidation).
func approvalDecisionRow(token string) []tele.InlineButton {
	return []tele.InlineButton{
		{Unique: callbackUnique, Text: "Approva", Data: callbackData(token, askuser.ActionAccept, "yes")},
		{Unique: callbackUnique, Text: "Rifiuta", Data: callbackData(token, askuser.ActionDecline, "")},
	}
}

// approvalMarkup is the keyboard for the in-turn relay, whose text already shows the full
// question (hitl.prompt renders p.Question).
func approvalMarkup(token string) *tele.ReplyMarkup {
	mk := &tele.ReplyMarkup{}
	mk.InlineKeyboard = [][]tele.InlineButton{approvalDecisionRow(token)}
	return mk
}

// approvalScopeMarkup is the keyboard for an approval that carries options: one button per
// option (same INDEX-not-value callback encoding as choiceMarkup — Telegram caps callback_data
// at 64 bytes and a scope label is long), then a Rifiuta button so declining stays one tap
// away. It deliberately does NOT reuse approvalDecisionRow: that row's generic "Approva" would
// be a FOURTH accept beside three that each say how long they last, and the one that says
// least would be the easiest to press.
func approvalScopeMarkup(token string, raw json.RawMessage, message bool) *tele.ReplyMarkup {
	opts := decodeOptions(raw)
	mk := &tele.ReplyMarkup{}
	rows := make([][]tele.InlineButton, 0, len(opts)+1)
	for i, o := range opts {
		rows = append(rows, []tele.InlineButton{{
			Unique: callbackUnique,
			Text:   scopeButtonText(o, message),
			Data:   callbackData(token, askuser.ActionAccept, strconv.Itoa(i)),
		}})
	}
	mk.InlineKeyboard = append(rows, []tele.InlineButton{{
		Unique: callbackUnique, Text: "Rifiuta", Data: callbackData(token, askuser.ActionDecline, ""),
	}})
	return mk
}

// isMessage reports a parked call that is a message that leaves, as its stored card says.
func isMessage(p askuser.Pending) bool {
	card, ok := approvaltext.FromContext(p.ResumeContext)
	return ok && card.Message
}

// messageToasts are what a press on a message says. The answer is taken before the message is sent,
// so they name the decision and never say it left.
var messageToasts = map[string]string{
	askuser.ActionAccept:  "Invio approvato ✓",
	askuser.ActionDecline: "Invio rifiutato",
}

// messageWords are the buttons of a message that leaves, by the words any other approval has.
var messageWords = map[string]string{
	"Approva": "Invia",
	"Rifiuta": "Non inviare",
}

// sayMessageWords rewords an approval keyboard for a message; what each button answers is the same.
func sayMessageWords(markup *tele.ReplyMarkup) {
	for _, row := range markup.InlineKeyboard {
		for i := range row {
			if word, ok := messageWords[row[i].Text]; ok {
				row[i].Text = word
			}
		}
	}
}

// scopeGrammar is this channel's copy for the gateway's approval scopes. The gateway ships
// a stable code (gateway_scope:<scope>:<subject>) plus an English fallback label, because it
// is not locale-aware — every surface writes its own words, the same split ResolveOutcome
// already uses. Telegram's own buttons are Italian, so these are too.
var scopeGrammar = map[string]string{
	"once":    "Approva una volta",
	"session": "Approva %s per questa conversazione",
	"always":  "Approva sempre, anche nei task: %s",
}

// messageScopeGrammar is scopeGrammar for a message that leaves. A longer yes holds for every message
// its tool sends, whoever it goes to, and says so, in what a phone shows of a button. The cockpit has
// the same words.
var messageScopeGrammar = map[string]string{
	"once":    "Invia",
	"session": "Invia sempre in questa chat, a chiunque",
	"always":  "Invia sempre, anche nei task, a chiunque",
}

// scopeButtonText renders one option's button. An option that is not a gateway scope, or a
// scope this build does not know, falls back to the label the server sent — never to a raw
// code on a button the operator has to press.
func scopeButtonText(o pauseOption, message bool) string {
	rest, ok := strings.CutPrefix(o.Value, "gateway_scope:")
	if !ok {
		return o.Label
	}
	scope, subject, ok := strings.Cut(rest, ":")
	if !ok {
		return o.Label
	}
	grammar := scopeGrammar
	if message {
		grammar = messageScopeGrammar
	}
	text, known := grammar[scope]
	if !known {
		return o.Label
	}
	if !strings.Contains(text, "%s") {
		return text
	}
	return fmt.Sprintf(text, subject)
}

// choiceMarkup builds one InlineButton per discrete option, each callback carrying
// the pause token + the option's INDEX (NOT its value): callback_data is capped at 64
// bytes by Telegram, and a free-prose option value (e.g. a full sentence) overflows it
// → BUTTON_DATA_INVALID (400). The index is resolved back to the value on the callback
// (resolveChoiceValue). A malformed/empty options blob degrades to a single cancel
// button so the user is never stuck.
func choiceMarkup(token string, raw json.RawMessage) *tele.ReplyMarkup {
	opts := decodeOptions(raw)
	mk := &tele.ReplyMarkup{}
	rows := make([][]tele.InlineButton, 0, len(opts)+1)
	for i, o := range opts {
		rows = append(rows, []tele.InlineButton{{
			Unique: callbackUnique,
			Text:   o.Label,
			Data:   callbackData(token, askuser.ActionAccept, strconv.Itoa(i)),
		}})
	}
	rows = append(rows, []tele.InlineButton{{
		Unique: callbackUnique, Text: "Annulla", Data: callbackData(token, askuser.ActionCancel, ""),
	}})
	mk.InlineKeyboard = rows
	return mk
}

// pauseOption is the decoded {label,value} an options pause carries.
type pauseOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// decodeOptions parses the paused_states.options jsonb into label/value pairs.
func decodeOptions(raw []byte) []pauseOption {
	if len(raw) == 0 {
		return nil
	}
	var opts []pauseOption
	if err := json.Unmarshal(raw, &opts); err != nil {
		return nil
	}
	return opts
}

// callbackData encodes token|action|value into an inline-button payload, guarding the FULL
// on-wire size (framing included — see fitsCallback). The value is kept compact
// (an option INDEX or a short marker), so the budget holds for a 36-char UUID token. The panic
// is a programming-invariant guard asserted by the markup tests: it can never fire in
// production and exists so lengthening the endpoint name or an action fails loudly in tests
// instead of silently at send time with a 400.
func callbackData(token, action, value string) string {
	data := strings.Join([]string{token, action, value}, callbackSep)
	if !fitsCallback(callbackUnique, data) {
		panic("telegram callback_data exceeds Telegram's 64-byte on-wire cap")
	}
	return data
}

// parseCallback splits a token|action|value payload, validating the token+action
// are present. A value may be empty (decline/cancel). A payload missing a
// delimiter is malformed → ok=false (the caller ignores it).
func parseCallback(data string) (token, action, value string, ok bool) {
	parts := strings.SplitN(data, callbackSep, 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", "", false
	}
	if len(parts) == 3 {
		value = parts[2]
	}
	return parts[0], parts[1], value, true
}
