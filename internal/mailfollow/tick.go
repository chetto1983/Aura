package mailfollow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"
	"github.com/chetto1983/aura/internal/identityctx"
)

const (
	// lineBehind is how old a watched row's line may grow before the sweep moves it to Lookback ago,
	// so a follow-up that waits for weeks does not have the sweep page through weeks of mail. A read
	// without an error does not prove Gofer's copy is current: a reply it syncs late keeps its old
	// date, so the line stays well behind.
	lineBehind = Lookback + 48*time.Hour
	// outageAfter is how long an account may fail to read before the person is told, and
	// outageEvery how often at most.
	outageAfter = time.Hour
	outageEvery = 24 * time.Hour
	// noticeItems is how many follow-ups one tick tells, a line each: the rest wait for the next.
	noticeItems = 10
)

// accountReadTimeout is gofermail.AccountReadTimeout, a var so a test can shorten it.
var accountReadTimeout = gofermail.AccountReadTimeout

// follows is what the sweep needs of *Store.
type follows interface {
	rowStore
	Expire(ctx context.Context, identityID string, id int64, deadline, lineAt time.Time) (bool, error)
	Postpone(ctx context.Context, identityID string, id int64, judged, next, lineAt time.Time) (bool, error)
	MoveLine(ctx context.Context, identityID string, id int64, behind, line time.Time) error
	MarkFailing(ctx context.Context, identityID, account string, now time.Time) error
	ClearFailing(ctx context.Context, identityID, account string) error
	ClaimOutageNotice(ctx context.Context, identityID, account string, now, dueBefore time.Time) (bool, error)
	Prune(ctx context.Context, identityID string, closedBefore time.Time) error
}

// Watch is the sweep of one identity's followed conversations.
type Watch struct {
	Store follows
	Mail  gofermail.Caller
	// Zone is the person's time zone, in which a deadline is judged and named. Nil is UTC.
	Zone func(ctx context.Context, identityID string) *time.Location
	Now  func() time.Time
}

// Tick tells who wrote in the followed conversations since their lines and which deadlines passed
// in silence, and forgets the follow-ups closed long ago. Every state change is a swap made before
// its line is written, so two ticks, or a tick and a stop, never tell one twice. A sweep with
// something to tell ends well whatever failed after: the text of a failed run is not pushed, and
// the row has already moved.
func (w *Watch) Tick(ctx context.Context, identityID string) (Outcome, error) {
	if identityID == "" {
		return Outcome{}, errors.New("the follow-ups need an identity")
	}
	ctx = identityctx.WithIdentityID(ctx, identityID)
	now := w.now()
	rows, err := w.Store.List(ctx, identityID, time.Time{})
	if err != nil {
		return Outcome{}, err
	}
	var swept []Follow
	var t told
	stale := false
	for _, f := range rows {
		switch {
		case f.State == StateOpen:
			t.open++
			swept = append(swept, f)
		case !f.ChangedAt.After(now.Add(-ClosedKept)):
			stale = true
		case f.State.Watched():
			swept = append(swept, f)
		}
	}
	if len(swept) > 0 {
		err = w.sweep(ctx, identityID, now, swept, &t)
	}
	if stale && err == nil {
		err = w.Store.Prune(ctx, identityID, now.Add(-ClosedKept))
	}
	out := t.outcome()
	if err != nil && out.Notice != "" {
		slog.Warn("mail follow-ups: the sweep told what it could", "error", err)
		out.Summary += " failed=store"
		return out, nil
	}
	return out, err
}

// sweep reads each account of the watched rows once. It changes nothing unless the accounts and the
// person's addresses could be listed.
func (w *Watch) sweep(ctx context.Context, identityID string, now time.Time, swept []Follow, t *told) error {
	accounts, err := gofermail.Accounts(ctx, w.Mail)
	if err != nil {
		return err
	}
	own, err := ownAddresses(ctx, w.Mail, accounts)
	if err != nil {
		return err
	}
	if len(accounts) > 0 && len(own) == 0 {
		return errNoOwnAddress
	}
	byAccount := map[string][]Follow{}
	var order []string
	for _, f := range swept {
		if byAccount[f.Account] == nil {
			order = append(order, f.Account)
		}
		byAccount[f.Account] = append(byAccount[f.Account], f)
	}
	var failed []error
	for _, id := range order {
		rows := byAccount[id]
		i := slices.IndexFunc(accounts, func(a gofermail.Account) bool { return a.ID == id })
		if i < 0 {
			failed = append(failed, w.missing(ctx, identityID, now, rows, t))
			continue
		}
		messages, err := w.read(ctx, accounts[i], now, rows, own)
		switch {
		// The run ending is not the account's failure.
		case ctx.Err() != nil:
			return errors.Join(append(failed, ctx.Err())...)
		case err != nil:
			// The class alone: an error's text may carry an address or a mail's words.
			slog.Warn("mail follow-ups: an account could not be read", "class", errorClass(err), "provider", accounts[i].Provider)
			failed = append(failed, w.unreadable(ctx, identityID, now, accounts[i], rows, t))
		default:
			failed = append(failed, w.settle(ctx, identityID, now, rows, messages, t))
		}
	}
	return errors.Join(failed...)
}

var errAccountNotSyncing = errors.New("the account is not syncing")

// errorClass is why an account was not read, in words that carry nothing of the mail's.
func errorClass(err error) string {
	switch {
	case errors.Is(err, errAccountNotSyncing):
		return "not syncing"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, gofermail.ErrTooManyPages):
		return "too many pages"
	default:
		return "call failed"
	}
}

// read is what arrived in rows' conversations. An account Gofer does not sync, or could not sync,
// holds stale mail: it is unreadable, not quiet.
func (w *Watch) read(ctx context.Context, a gofermail.Account, now time.Time, rows []Follow, own map[string]bool,
) ([]Message, error) {
	if !a.MailSync || a.SyncError != "" {
		return nil, errAccountNotSyncing
	}
	lines, wantSent := make(map[string]time.Time, len(rows)), map[string]bool{}
	for _, f := range rows {
		lines[f.ThreadID] = f.LineAt
		// Only a message the Sent folders hold reopens a follow-up or moves its passed deadline.
		wantSent[f.ThreadID] = f.State != StateOpen || f.Deadline.Before(now)
	}
	ctx, cancel := context.WithTimeout(ctx, accountReadTimeout)
	defer cancel()
	return Since(ctx, w.Mail, a.ID, lines, own, wantSent)
}

// missing is an account the list of accounts lacks. Its open follow-ups run the outage's clock, and
// are dropped once it has run for outageAfter: an answer short of an account for a moment drops
// nothing. An expired one has nothing left to lose.
func (w *Watch) missing(ctx context.Context, identityID string, now time.Time, rows []Follow, t *told) error {
	if now.Sub(outageStart(rows, now)) < outageAfter {
		return w.Store.MarkFailing(ctx, identityID, rows[0].Account, now)
	}
	var failed []error
	for _, f := range rows {
		if f.State != StateOpen {
			continue
		}
		if t.full() {
			break
		}
		moved, err := w.Store.Transition(ctx, identityID, f.ID, StateOpen, StateDropped, time.Time{}, time.Time{})
		failed = append(failed, err)
		if moved {
			t.removed++
			t.items = append(t.items, item{line: fmt.Sprintf("«%s»: non la seguo più, il suo account di posta è stato rimosso.", subjectOf(f))})
		}
	}
	return errors.Join(failed...)
}

// outageStart is when the outage of rows' account began, now when it has none yet.
func outageStart(rows []Follow, now time.Time) time.Time {
	since := now
	for _, f := range rows {
		if !f.FailingSince.IsZero() && f.FailingSince.Before(since) {
			since = f.FailingSince
		}
	}
	return since
}

// unreadable keeps rows open and starts, or runs on in, the account's outage. It is told after
// outageAfter and then at most every outageEvery, whichever row of the account it was told on.
func (w *Watch) unreadable(ctx context.Context, identityID string, now time.Time, a gofermail.Account, rows []Follow, t *told) error {
	kind := gofermail.ProviderName(a.Provider)
	t.unread = append(t.unread, kind)
	if err := w.Store.MarkFailing(ctx, identityID, a.ID, now); err != nil {
		return err
	}
	since, last := outageStart(rows, now), time.Time{}
	for _, f := range rows {
		if f.FailureNotice.After(last) {
			last = f.FailureNotice
		}
	}
	due := now.Add(-outageEvery)
	if now.Sub(since) < outageAfter || last.After(due) {
		return nil
	}
	claimed, err := w.Store.ClaimOutageNotice(ctx, identityID, a.ID, now, due)
	if claimed {
		sentence := "Non riesco a leggere la posta di " + kind + ": le mail seguite lì restano in attesa."
		if !slices.Contains(t.outages, sentence) {
			t.outages = append(t.outages, sentence)
		}
	}
	return err
}

func subjectOf(f Follow) string {
	if f.Subject == "" {
		return gofermail.NoSubject
	}
	return f.Subject
}

func (w *Watch) now() time.Time {
	if w.Now == nil {
		return time.Now().UTC()
	}
	return w.Now()
}
