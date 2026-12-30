package telegram

import (
	"errors"
	"log/slog"
	"time"

	tele "gopkg.in/telebot.v4"
)

// A job's answer is spoken to someone who is not at the chat, and the job is over once it is stored: an
// answer Telegram does not take would be lost to them in silence. So the chat is tried before the
// answer is made, and what it refuses after that is sent again.

// jobChatRetry is how long a chat that could not be reached is left alone.
const jobChatRetry = 30 * time.Second

// jobSendWaits come before each new try at the text a chat did not take. A chat that asks for a longer
// wait has it, up to jobSendLongest.
var jobSendWaits = []time.Duration{5 * time.Second, 15 * time.Second, 45 * time.Second}

const jobSendLongest = 5 * time.Minute

// unsentTexter is a content consumer that can send again what Telegram did not take of its text.
type unsentTexter interface {
	unsentErr() error
	sendUnsent() error
}

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

// jobsWait reports that the chat could not be reached a moment ago.
func (t *Telegram) jobsWait(chatID int64) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return time.Now().Before(t.jobsAfter[chatID])
}

// reaches shows the person that Aura is typing, to know whether the chat can have an answer now. One
// that refused the bot for good can: its answer is read in the cockpit, and must not wait for ever.
func (t *Telegram) reaches(sender botSender, chatID int64) bool {
	notifier, ok := sender.(botNotifier)
	if !ok {
		return true
	}
	err := notifier.Notify(tele.ChatID(chatID), tele.Typing)
	t.mu.Lock()
	defer t.mu.Unlock()
	if err == nil || refusedForGood(err) {
		delete(t.jobsAfter, chatID)
		return true
	}
	wait := max(jobChatRetry, floodWait(err))
	t.jobsAfter[chatID] = time.Now().Add(wait)
	slog.Warn("telegram: the chat cannot be reached, a job's answer waits", "chat_id", chatID, "retry_in", wait, "err", err)
	return false
}

// sendAgain sends what Telegram did not take of a job's answer. The channel's stop ends it.
func (t *Telegram) sendAgain(chatID int64, shown eventConsumer) {
	text, ok := shown.(unsentTexter)
	if !ok {
		return
	}
	t.mu.Lock()
	stopping := t.stopping
	t.mu.Unlock()
	err := text.unsentErr()
	for _, wait := range jobSendWaits {
		wait = max(wait, floodWait(err))
		if err == nil || refusedForGood(err) || wait > jobSendLongest || !waits(stopping, wait) {
			break
		}
		err = text.sendUnsent()
	}
	if err != nil {
		slog.Error("telegram: a job's answer was not sent, it is in its conversation", "chat_id", chatID, "err", err)
	}
}

// waits reports whether the wait came to its end.
func waits(stopping <-chan struct{}, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-stopping:
		return false
	case <-timer.C:
		return true
	}
}

// floodWait is how long Telegram asks to be left alone, zero when it does not.
func floodWait(err error) time.Duration {
	flood, _ := errors.AsType[tele.FloodError](err)
	return time.Duration(flood.RetryAfter) * time.Second
}

// refusedForGood is a refusal no new try changes: of this chat, or of the bot's token.
func refusedForGood(err error) bool {
	_, ok := errors.AsType[undeliverable](classified(err))
	return ok || errors.Is(err, tele.ErrUnauthorized)
}
