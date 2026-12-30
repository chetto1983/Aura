package channels

import "context"

// Deliverer is an OPTIONAL channel capability: a started Channel MAY also
// implement it. The Registry runtime-asserts ch.(Deliverer) and skips a channel
// that does not — zero registry change for a future channel.
//
// The tri-state return is load-bearing — the dispatch precedence (Phase 20 R4,
// plan 20-03) and the Registry fan-out (R2) both depend on it:
//
//	(false, nil) = not my user      → try the next channel
//	(true,  nil) = delivered        → stop
//	(false, err) = owns-but-failed  → stop, do NOT try siblings
//
// (false, err) must NOT be read as "try the next channel": that would let one
// identity's message leak to a second channel on a transient error (double-
// delivery). The contract travels with the type so every consumer honors it.
type Deliverer interface {
	Deliver(ctx context.Context, identityID, text string) (delivered bool, err error)
}

// ConversationDeliverer is the conversation-scoped counterpart to Deliverer.
// A channel returns true only when both the identity and conversation belong to
// that channel. Owning the identity alone is insufficient: asynchronous outcomes
// must stay on the surface they originated from. The tri-state contract is the
// same as Deliverer. An error whose OwnerUnknown() reports true (errors.As) came before the channel
// could tell whether the conversation is its own.
type ConversationDeliverer interface {
	DeliverConversation(ctx context.Context, identityID, conversationID, text string) (delivered bool, err error)
}

// TelegramAccountDeliverer is the Telegram channel's capability to push to one account an identity
// links, by its Telegram user id, for a scheduled task that names its recipients
// (docs/superpowers/specs/2026-10-28-telegram-push-recipients-design.md). The tri-state contract
// is Deliverer's, with one difference: an account the identity no longer links is an error, never
// "not mine", because the push skips it and must not reach another account. An error whose
// Permanent() reports true (errors.As) cannot succeed on a retry: the account is unlinked, the bot
// was blocked, the chat is gone.
type TelegramAccountDeliverer interface {
	DeliverToTelegramAccount(ctx context.Context, identityID string, telegramUserID int64, text string) (delivered bool, err error)
}

// Button is one answer a pushed notice offers: the label the person sees and the data its press
// carries back to the channel.
type Button struct {
	Text string
	Data string
}

// ButtonDeliverer is the Telegram channel's capability to push a notice with answer buttons, to
// one linked account or, with telegramUserID 0, to the identity's last-seen chat. The tri-state
// contract is TelegramAccountDeliverer's.
type ButtonDeliverer interface {
	DeliverButtons(ctx context.Context, identityID string, telegramUserID int64, text string, buttons []Button) (delivered bool, err error)
}

// JobChannel is what a channel does for the background jobs asked for in its own chats: mine is false
// for a conversation that is not one of them, or when the channel cannot send now.
type JobChannel interface {
	// AnswerJob starts the answer to an ended job in its chat. started is false while the chat is busy
	// or waits for the person: the caller tries again.
	AnswerJob(ctx context.Context, identityID, conversationID, fanoutKey string) (mine, started bool, err error)
	// ShowPause shows a question that is asked outside any answer of the chat.
	ShowPause(ctx context.Context, identityID, conversationID, pauseToken string) (mine bool, err error)
}
