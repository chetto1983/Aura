package mailfollow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/chetto1983/aura/internal/gofermail"
)

// overdue is a row whose deadline passed in silence. thread is the conversation its anchor is in now,
// "" when the mail server has no such message.
type overdue struct {
	Follow
	verdict verdict
	thread  string
}

// anchored finds where the anchor of each row is now. Gofer makes a thread id itself and moves
// conversations to another, so silence under the old one proves nothing. It returns the rows it could
// tell, for one message that cannot be read says nothing of the others.
func (w *Watch) anchored(ctx context.Context, rows []overdue) ([]overdue, error) {
	var found []overdue
	var failed []error
	for _, row := range rows {
		m, err := anchorMessage(ctx, w.Mail, row.Account, row.AnchorID)
		if err != nil && !errors.Is(err, gofermail.ErrNoMessage) {
			failed = append(failed, err)
			if ctx.Err() != nil {
				break
			}
			continue
		}
		row.thread = m.ThreadID
		found = append(found, row)
	}
	return found, errors.Join(failed...)
}

// expire tells the deadlines of rows whose conversation is where it was. One that moved is read in its
// new thread by the next tick, from the same line, and one that is gone is dropped.
func (w *Watch) expire(ctx context.Context, identityID string, rows []overdue, t *told) error {
	var failed []error
	for _, f := range rows {
		switch f.thread {
		case f.ThreadID:
			moved, err := w.Store.Close(ctx, identityID, f.ID, StateExpired, f.Deadline)
			failed = append(failed, err)
			if moved {
				t.count(f.ID, f.verdict)
			}
		case "":
			moved, err := w.Store.Close(ctx, identityID, f.ID, StateDropped, f.Deadline)
			failed = append(failed, err)
			if moved {
				t.lose(f.Follow, "conversation gone", "non trovo più questa conversazione nella posta, quindi smetto di seguirla.")
			}
		default:
			failed = append(failed, w.moveThread(ctx, identityID, f))
		}
	}
	return errors.Join(failed...)
}

// moveThread follows the conversation to its new thread, or drops the row in silence when another one
// watches that thread.
func (w *Watch) moveThread(ctx context.Context, identityID string, f overdue) error {
	_, err := w.Store.MoveThread(ctx, identityID, f.ID, f.ThreadID, f.thread)
	if !errors.Is(err, ErrThreadFollowed) {
		return err
	}
	dropped, err := w.Store.Close(ctx, identityID, f.ID, StateDropped, f.Deadline)
	if dropped {
		logDropped(f.Follow, "conversation followed by another")
	}
	return err
}

// lose counts and tells a row dropped for reason: sentence is what follows its subject.
func (t *told) lose(f Follow, reason, sentence string) {
	logDropped(f, reason)
	t.removed++
	t.items = append(t.items, item{line: fmt.Sprintf("«%s»: %s", subjectOf(f), sentence)})
}

// logDropped says why a follow-up was dropped, in words that carry nothing of the mail's.
func logDropped(f Follow, reason string) {
	slog.Info("mail follow-ups: dropped", "follow_id", f.ID, "account_id", f.Account, "reason", reason)
}
