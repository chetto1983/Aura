package telegram

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	tele "gopkg.in/telebot.v4"

	"github.com/chetto1983/aura/internal/channels"
)

// compile-time proof that *Telegram satisfies the optional channels.Deliverer
// capability — the Registry runtime-asserts it to route identity-keyed pushes
// (Phase 20 R3) without any registry change.
var _ channels.Deliverer = (*Telegram)(nil)
var _ channels.ConversationDeliverer = (*Telegram)(nil)

// accountResolver is the narrow identity→account seam the pushes read. *Store
// satisfies it; declaring it consumer-side keeps delivery unit-testable with a stub
// and free of a DB. A non-UUID/missing identity surfaces as a wrapped pgx.ErrNoRows
// from GetAccountByIdentity, and as no account from LinkedAccounts, so both mean
// "not my user".
type accountResolver interface {
	GetAccountByIdentity(ctx context.Context, identityID string) (Account, error)
	LinkedAccounts(ctx context.Context, identityID string) ([]Account, error)
}

// Deliver pushes text to the 1:1 Telegram chat owned by identityID, satisfying
// channels.Deliverer (Phase 20 R3). It honors the tri-state contract:
//
//	(false, nil) = not my user (no account / 'local' / no bot) → caller tries next
//	(true,  nil) = delivered
//	(false, err) = owns-but-failed (resolve or send error) → caller stops, no siblings
func (t *Telegram) Deliver(ctx context.Context, identityID, text string) (bool, error) {
	return t.deliver(ctx, identityID, "", text, nil)
}

// DeliverConversation pushes only when conversationID is the deterministic Telegram
// thread of one of the identity's linked accounts, and pushes to that account. A
// linked Telegram account does not make arbitrary cockpit or CLI conversations
// Telegram-owned.
func (t *Telegram) DeliverConversation(ctx context.Context, identityID, conversationID, text string) (bool, error) {
	if conversationID == "" {
		return false, nil
	}
	return t.deliver(ctx, identityID, conversationID, text, nil)
}

func (t *Telegram) deliver(ctx context.Context, identityID, requiredConversationID, text string, markup *tele.ReplyMarkup) (bool, error) {
	sender, resolver, ok := t.pushSeams()
	if !ok {
		return false, nil
	}
	acct, found, err := recipient(ctx, resolver, identityID, requiredConversationID)
	if err != nil {
		return false, unresolved{fmt.Errorf("telegram deliver: resolve identity %s: %w", identityID, err)}
	}
	if !found {
		return false, nil // not my user → try next channel
	}
	if err := t.sendText(ctx, sender, acct.TelegramUserID, text, markup); err != nil {
		return false, err
	}
	return true, nil
}

// unresolved is a push whose account could not be looked up: the person may have none.
type unresolved struct{ err error }

func (u unresolved) Error() string    { return u.err.Error() }
func (u unresolved) Unwrap() error    { return u.err }
func (unresolved) OwnerUnknown() bool { return true }

// pushSeams reads the sender under t.mu (it may be nil after Stop — Pitfall 4: never deref a
// racing nil bot) and the account resolver. ok=false, either missing, means the channel cannot
// push, so the caller returns (false, nil) and lets the route fall-back handle delivery.
func (t *Telegram) pushSeams() (botSender, accountResolver, bool) {
	t.mu.Lock()
	sender := t.deliverSender()
	t.mu.Unlock()
	if sender == nil {
		return nil, nil, false
	}
	resolver := t.accountResolver()
	return sender, resolver, resolver != nil
}

// sendText pushes text to one chat. The Bot API rejects a message over 4096 runes outright, so
// an unsplit push of a long agent_job summary was lost in full — the interactive path has always
// split (renderer.go), the push path never did. Same splitter, same package: a second one would
// drift. splitTelegramText returns nil only for the empty string, where the single-send
// behaviour (and its API error) is preserved deliberately.
//
// Formatted as a chat answer is, with each link's address written out, and no link preview: a
// push can quote a mail's subject, and a link must not hide where it goes nor a preview make
// Telegram fetch a URL its sender chose (spec 2026-10-31-mail-calendar-watch-design.md §5.6,
// operator 2026-12-21). Text Telegram cannot parse goes again as written. A markup, when there
// is one, goes on the last part, under the whole text. A keyboard Telegram refuses would be refused again on every retry,
// so that last part is sent again without it, and only that part: the ones before it arrived, and
// losing the answers costs less than losing the notice.
func (t *Telegram) sendText(ctx context.Context, sender botSender, telegramUserID int64, text string, markup *tele.ReplyMarkup) error {
	chunks := splitTelegramText(text, telegramTextCap)
	if len(chunks) == 0 {
		chunks = []string{text}
	}
	for i, chunk := range chunks {
		if i > 0 {
			if err := t.paceDeliver(ctx, t.chatRateLimit()); err != nil {
				return fmt.Errorf("telegram deliver: pacing chunk %d/%d to %d: %w", i+1, len(chunks), telegramUserID, err)
			}
		}
		opts := &tele.SendOptions{DisableWebPagePreview: true}
		if i == len(chunks)-1 {
			opts.ReplyMarkup = markup
		}
		err := sendPushChunk(sender, tele.ChatID(telegramUserID), chunk, opts)
		if err != nil && opts.ReplyMarkup != nil && refusedKeyboard(classified(err)) {
			slog.Warn("telegram deliver: Telegram refused the answers; the notice goes without them", "err", err)
			opts.ReplyMarkup = nil
			err = sendPushChunk(sender, tele.ChatID(telegramUserID), chunk, opts)
		}
		if err != nil {
			// Stop at the first failure rather than pushing the remainder: the chat has
			// already received chunks 1..i, and continuing past a rate-limit rejection
			// only deepens the hole. The caller's retry re-sends the WHOLE text, so a
			// mid-sequence failure costs a duplicated prefix — accepted, because the
			// alternative (per-chunk delivery state) is a durable cursor this push path
			// has no room for.
			return classified(fmt.Errorf("telegram deliver: send chunk %d/%d to %d: %w", i+1, len(chunks), telegramUserID, err))
		}
	}
	return nil
}

func sendPushChunk(sender botSender, to tele.Recipient, chunk string, opts *tele.SendOptions) error {
	opts.ParseMode = tele.ModeHTML
	_, err := sender.Send(to, RenderTelegramPushHTML(chunk), opts)
	if isCantParseEntities(err) {
		opts.ParseMode = tele.ModeDefault
		_, err = sender.Send(to, PlainTextFallback(chunk), opts)
	}
	return err
}

// refusedKeyboard is a Bad Request on a send that no retry fixes and that is not about the chat:
// a chat that is gone, or a bot that was blocked, is classified permanent and refused with or
// without the keyboard.
func refusedKeyboard(err error) bool {
	var refused *tele.Error
	var gone undeliverable
	return errors.As(err, &refused) && refused.Code == http.StatusBadRequest && !errors.As(err, &gone)
}

// recipient picks the account a push goes to. A push bound to a conversation goes to the
// linked account whose Telegram thread that conversation is: the conversation names the
// chat, so the identity's other links are not candidates. convID is a one-way hash, so
// each link is hashed and compared; an identity links a handful. Any other push goes to
// the identity's account. found=false with no error is "not my user".
func recipient(ctx context.Context, resolver accountResolver, identityID, conversationID string) (Account, bool, error) {
	if conversationID != "" {
		return linkedAccount(ctx, resolver, identityID, func(acct Account) bool {
			return convID(acct.TelegramUserID) == conversationID
		})
	}
	acct, err := resolver.GetAccountByIdentity(ctx, identityID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, false, nil
	}
	if err != nil {
		return Account{}, false, err
	}
	return acct, true, nil
}

// linkedAccount returns the identity's linked account that match accepts; found=false when
// none does.
func linkedAccount(ctx context.Context, resolver accountResolver, identityID string, match func(Account) bool) (Account, bool, error) {
	linked, err := resolver.LinkedAccounts(ctx, identityID)
	if err != nil {
		return Account{}, false, err
	}
	for _, acct := range linked {
		if match(acct) {
			return acct, true, nil
		}
	}
	return Account{}, false, nil
}

// paceDeliver waits between chunks so a long split message does not trip Telegram's
// per-chat flood limit (the renderer paces for the same reason). It is ctx-aware: a
// cancelled delivery stops mid-sequence instead of sleeping out the remaining chunks.
// deliverSleep is the unexported test seam — set, it replaces the wait entirely, so a
// multi-chunk test does not pay the real 1s-per-chunk rate limit.
func (t *Telegram) paceDeliver(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	if t.deliverSleep != nil {
		t.deliverSleep(d)
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// deliverSender returns the botSender Deliver pushes through. It MUST be called
// under t.mu. The test override (deliverBot) wins so a recording double is injected
// without a live API; otherwise the live *tele.Bot (nil before Start / after Stop)
// is used. A nil result means the channel cannot push.
func (t *Telegram) deliverSender() botSender {
	if t.deliverBot != nil {
		return t.deliverBot
	}
	if t.bot == nil {
		return nil
	}
	return t.bot
}

// accountResolver resolves the identity→account seam: the test override wins, else
// the live *Store (nil when onboarding is unwired).
func (t *Telegram) accountResolver() accountResolver {
	if t.deliverResolver != nil {
		return t.deliverResolver
	}
	if t.deps.Store == nil {
		return nil
	}
	return t.deps.Store
}
