// Package telegram — this file is the per-turn LIFECYCLE: the single inbound-turn
// entry point (runTurn / runTurnWithAssets), the channel-agnostic turn-context
// injection (composeTurnContext), and the off-poller turn spawn (startTurn). Split out
// of bot_dispatch.go (refactor-on-touch, CLAUDE.md ≤600 LOC) so the dispatch file keeps
// only the inbound routing.
package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/assets"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	tele "gopkg.in/telebot.v4"
)

// runTurn drives ONE inbound turn through the per-turn fanout under a cancellable
// ctx registered with the command dispatcher so a concurrent /cancel aborts it
// (SC#3). The cancel func is deregistered when the turn returns so a later /cancel
// never fires a stale one. inboundWasVoice flags the echo-modality TTS-out path
// (plan 13-10 Task 3 reads it).
func (t *Telegram) runTurn(daemonCtx context.Context, c tele.Context, chatID int64, text string, inboundWasVoice bool) {
	t.runTurnWithAssets(daemonCtx, c, chatID, text, nil, inboundWasVoice)
}

// runTurnWithAssets is the single inbound-turn entry point: it injects the
// channel-agnostic turn context (this turn's attachments + the thread's knowledge
// catalog) once, then drives the turn. Text handlers call runTurn (nil attachments);
// the asset handler passes the just-ingested asset so its attachment block and the
// catalog of the thread's other docs are composed by the SAME shared seam the AG-UI
// gateway uses — no per-channel duplication. As in the web chat, the composed text
// reaches the model for this round only and the conversation keeps what was sent:
// a stored message carrying the catalog would embed near every other one that does.
func (t *Telegram) runTurnWithAssets(daemonCtx context.Context, c tele.Context, chatID int64, text string, attachments []assets.Asset, inboundWasVoice bool) {
	messageID := 0
	if inbound := c.Message(); inbound != nil {
		messageID = inbound.ID
	}
	t.runTurnRooted(daemonCtx, c, chatID, messageID, text, attachments, inboundWasVoice)
}

// runTurnRooted is runTurnWithAssets with the message the turn's operation is rooted at
// (telegramTurnOperation). A pressed button passes 0, so that each press has its own root: the
// callback's message is the one the button hangs under, which every press on it shares.
func (t *Telegram) runTurnRooted(daemonCtx context.Context, c tele.Context, chatID int64, messageID int, text string, attachments []assets.Asset, inboundWasVoice bool) {
	msg := &TurnMessage{
		Visible: sentText(text, attachments),
		Model:   t.composeTurnContext(daemonCtx, chatID, attachments, text),
	}
	attachmentIDs := assetIDs(attachments)
	daemonCtx = assets.WithTurnAttachments(t.withTurnMediaProjection(daemonCtx, chatID, attachments), attachmentIDs)
	t.startTurn(daemonCtx, t.sender(c), chatID, messageID, msg, inboundWasVoice,
		t.onBusyRedirect(c, chatID, *msg, attachmentIDs, inboundWasVoice))
}

// sentText is the message as the conversation records it: what the operator typed, or
// for a voice note its transcript. An audio asset is never in the knowledge catalog, so
// no later round could read what was said any other way.
func sentText(text string, attachments []assets.Asset) string {
	for _, attachment := range attachments {
		if attachment.Modality == assets.ModalityAudio && strings.TrimSpace(attachment.Summary) != "" {
			return attachment.Summary
		}
	}
	return text
}

// assetIDs lists the attachments the way the runner reads them off the turn's context
// (assets.WithTurnAttachments), as the web chat hands them over: it records them on the
// user row, and a turn that carries any is never a reusable effort label.
func assetIDs(attachments []assets.Asset) []string {
	ids := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		ids = append(ids, attachment.ID)
	}
	return ids
}

// onBusyRedirect builds startTurn's onBusy callback for a chat where registerTurn
// found a turn already live. With a wired steer inbox: plain text (no
// attachments) redirects the running turn (D-03), an attachment is HELD in the
// per-chat pending slot and delivered when the live turn ends (D-05,
// bot_dispatch_queue.go). An unwired inbox (the composition root's explicit
// rollback) keeps today's turnBusyMessage for both. A steer carries the
// operator's words, never the attachment block / knowledge catalog
// composeTurnContext adds (T-52-33) — that treatment is for a fresh turn only.
func (t *Telegram) onBusyRedirect(c tele.Context, chatID int64, msg TurnMessage, attachmentIDs []string, inboundWasVoice bool) func() {
	return func() {
		if t.deps.Steer == nil {
			t.reply(c, turnBusyMessage)
			return
		}
		if len(attachmentIDs) > 0 {
			t.enqueueBusyTurn(c, chatID, msg, attachmentIDs, inboundWasVoice)
			return
		}
		t.steerBusyTurn(c, chatID, msg.Visible)
	}
}

// composeTurnContext augments the inbound text with the channel-agnostic per-turn
// context via the shared assets seam, keyed by the chat's linked identity and its
// conversation thread (convID). It is best-effort: with no asset service it returns the
// text unchanged; an unresolved account drops only the catalog (the attachment block,
// which needs no identity, still renders). The identity is the chat's, as for the turn
// itself (scopeTurnToIdentity): on a button press the message's sender is the bot.
func (t *Telegram) composeTurnContext(ctx context.Context, chatID int64, attachments []assets.Asset, text string) string {
	if t.deps.Assets == nil {
		return text
	}
	var identityID string
	if scoped, ok := t.scopeTurnToIdentity(ctx, chatID); ok {
		identityID = identityctx.IdentityID(scoped)
	}
	return t.deps.Assets.BuildTurnContext(ctx, identityID, convID(chatID), attachments, nil, text)
}

func (t *Telegram) startTurn(
	daemonCtx context.Context,
	sender botSender,
	chatID int64,
	messageID int,
	msg *TurnMessage,
	inboundWasVoice bool,
	onBusy func(),
) {
	if t.deps.Turn == nil {
		slog.Warn("telegram: inbound message but no turn driver wired", "chat", chatID)
		return
	}
	// D-23/D-24 per-user routing: scope the whole turn to the linked user's Aura
	// identity so every downstream store/tool/sidecar isolates to THEM (never the
	// local admin or a sibling user, T-36-11-I2). startTurn is the SINGLE choke point
	// every inbound-turn spawn passes through — a fresh message (runTurnWithAssets),
	// an indexed document once its conversion finishes (bot_dispatch_docwait.go), and a
	// HITL-resume continuation (bot_dispatch_hitl.go) — so scoping here holds for all of them
	// without per-path duplication.
	//
	// FAIL CLOSED (HI-03): if the id does not resolve, DROP the turn rather than run it
	// on an unscoped ctx. An unscoped ctx would let every downstream resolver apply its
	// `local` (admin) fallback, so a group-chat / divergent-key update would impersonate
	// the operator. This is NOT the onBusy path (that is "a previous request is still
	// running"); a refused-because-unscoped turn simply does not start.
	scoped, ok := t.scopeTurnToIdentity(daemonCtx, chatID)
	if !ok {
		slog.Warn("telegram: unscoped turn refused (no linked identity)", "chat", chatID)
		return
	}
	rooted, err := telegramTurnOperation(scoped, chatID, messageID)
	if err != nil {
		slog.Error("telegram: turn operation context failed", "chat", chatID, "err", err)
		return
	}
	daemonCtx = rooted

	turnCtx, cancel := context.WithCancel(daemonCtx)
	if !t.cmds.registerTurn(chatID, cancel) {
		cancel()
		if onBusy != nil {
			onBusy()
		}
		return
	}
	// Run the turn OFF the telebot handler goroutine: telebot dispatches updates
	// sequentially, so a synchronous turn blocks the poller — a long/hung turn would
	// freeze the whole bot AND make /cancel undeliverable (it can never reach its
	// handler to fire the cancel). Capture the stable bot + recipient before spawning
	// (the tele.Context is recycled once the handler returns). The goroutine is
	// tracked by t.wg so Stop drains it (goleak-clean).
	t.wg.Go(func() {
		defer cancel()
		defer t.cmds.unregisterTurn(chatID)
		// No chat-action pulse here: the status pane owns it for the whole turn
		// (media_action.go) so "typing…" can become "sending video…" while a generation
		// runs. A second pulse would overwrite that on its own tick.
		t.handleTurn(turnCtx, sender, chatID, msg, inboundWasVoice)
		// deliverPendingTurn runs BEFORE the deferred unregisterTurn above (defers
		// fire in reverse order strictly at return, and this call sits before the
		// function returns) — so a media message queued while THIS turn was live is
		// delivered under the SAME registration and the SAME scoped turnCtx (D-05).
		t.deliverPendingTurn(turnCtx, sender, chatID)
	})
}

// telegramTurnOperation attaches the trusted parent operation from which the
// agent derives one stable idempotency child per mutating tool call. A normal
// Telegram update is identified by its deterministic chat conversation plus
// message id, so replaying the same update reuses the root while later messages
// cannot collide. Synthetic continuations without an inbound message id receive
// an explicit nonce instead.
//
// Telegram is an interactive operator ingress like the REPL, so it uses the
// existing ScopeCLICommand registry entry; the telegram-turn key prefix keeps
// the two ingress namespaces disjoint without widening the persisted finite-scope
// CHECK.
func telegramTurnOperation(ctx context.Context, chatID int64, messageID int) (context.Context, error) {
	identityID := identityctx.IdentityID(ctx)
	if identityID == "" {
		return ctx, nil
	}
	conversationID := convID(chatID)
	seed := struct {
		Version        string `json:"version"`
		ConversationID string `json:"conversation_id"`
		MessageID      int    `json:"message_id,omitempty"`
		Nonce          string `json:"nonce,omitempty"`
	}{
		Version:        "telegram-turn-v2",
		ConversationID: conversationID,
		MessageID:      messageID,
	}
	key := fmt.Sprintf("telegram-turn:%s:%d", conversationID, messageID)
	if messageID <= 0 {
		nonce, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("mint telegram continuation operation id: %w", err)
		}
		seed.Version = "telegram-turn-continuation-v1"
		seed.MessageID = 0
		seed.Nonce = nonce.String()
		key = fmt.Sprintf("telegram-turn:%s:continuation:%s", conversationID, nonce)
	}
	fingerprint, err := idempotency.FingerprintTyped(seed)
	if err != nil {
		return nil, fmt.Errorf("fingerprint telegram turn operation: %w", err)
	}
	return idempotency.WithOperation(ctx, idempotency.Operation{
		Key: idempotency.OperationKey{
			IdentityID: identityID,
			Scope:      idempotency.ScopeCLICommand,
			Key:        key,
		},
		Fingerprint: fingerprint,
	})
}

// scopeTurnToIdentity wraps ctx with the linked user's Aura identity id (D-23/D-24),
// resolved from the chat's telegram user id through the SAME account seam the
// reject-unlinked gate uses. Aura's Telegram is a personal DM channel — the private-chat
// gate (requireLinkedMessage) enforces msg.Chat.ID == msg.Sender.ID, so the gate's
// sender-id key and this per-chat scope key are provably the same id.
//
// It FAILS CLOSED (HI-03): on a nil resolver OR a GetAccountByTelegramID miss it returns
// (ctx, false) so startTurn DROPS the turn — an unresolved principal is NEVER left on an
// unscoped ctx, which every downstream resolver would silently upgrade to its `local`
// (admin) fallback. Only a resolved account returns (scoped ctx, true).
func (t *Telegram) scopeTurnToIdentity(ctx context.Context, chatID int64) (context.Context, bool) {
	accounts := t.accountsForDispatch()
	if accounts == nil {
		return ctx, false
	}
	account, err := accounts.GetAccountByTelegramID(ctx, chatID)
	if err != nil {
		return ctx, false
	}
	return identityctx.WithIdentityID(ctx, account.IdentityID), true
}

func (t *Telegram) sendBusy(sender botSender, chatID int64) {
	if sender == nil {
		return
	}
	if _, err := sender.Send(tele.ChatID(chatID), turnBusyMessage); err != nil {
		slog.Warn("telegram: busy reply send failed", "chat", chatID, "err", err)
	}
}
