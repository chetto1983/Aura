package mailfollow

import (
	"context"
	"errors"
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
	// noticeItems is how many follow-ups one tick tells: the rest wait for the next.
	noticeItems = 10
)

// accountReadTimeout is gofermail.AccountReadTimeout, a var so a test can shorten it.
var accountReadTimeout = gofermail.AccountReadTimeout

// follows is what the sweep needs of *Store.
type follows interface {
	rowStore
	Close(ctx context.Context, identityID string, id int64, to State, judged time.Time) (bool, error)
	MoveThread(ctx context.Context, identityID string, id int64, from, to string) (bool, error)
	Postpone(ctx context.Context, identityID string, id int64, judged, next time.Time) (bool, error)
	MoveLine(ctx context.Context, identityID string, id int64, behind, line time.Time) error
	MarkFailing(ctx context.Context, identityID, account string, now time.Time) error
	ClearFailing(ctx context.Context, identityID, account string) error
	ClaimOutageNotice(ctx context.Context, identityID, account string, now, dueBefore time.Time) (bool, error)
	FailLists(ctx context.Context, identityID string, now, failingBefore, dueBefore time.Time) (bool, error)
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
// it is told, so two ticks, or a tick and a stop, never tell one twice. A sweep with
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
	out := t.outcome(now)
	if err != nil && out.Notice != "" {
		slog.Warn("mail follow-ups: the sweep told what it could", "error", err)
		out.Summary += " failed=store"
		return out, nil
	}
	return out, err
}

// sweep reads each account of the watched rows once. Unless the accounts and the person's addresses
// could be listed, it changes nothing but the outage's clock.
func (w *Watch) sweep(ctx context.Context, identityID string, now time.Time, swept []Follow, t *told) error {
	accounts, own, err := w.lists(ctx)
	switch {
	// The run ending is not the mail's failure.
	case ctx.Err() != nil:
		return ctx.Err()
	case err != nil:
		return w.unlisted(ctx, identityID, now, err, t)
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
		if ctx.Err() != nil {
			return errors.Join(append(failed, ctx.Err())...)
		}
		rows := byAccount[id]
		i := slices.IndexFunc(accounts, func(a gofermail.Account) bool { return a.ID == id })
		if i < 0 {
			failed = append(failed, w.missing(ctx, identityID, now, rows, t))
			continue
		}
		failed = append(failed, w.sweepAccount(ctx, identityID, now, accounts[i], rows, own, t))
	}
	return errors.Join(failed...)
}

// sweepAccount reads what arrived in rows' conversations and changes the rows it decides. What someone
// wrote is told first: a deadline needs another read, whose failure must not hide a reply.
func (w *Watch) sweepAccount(ctx context.Context, identityID string, now time.Time, a gofermail.Account, rows []Follow,
	own map[string]bool, t *told,
) error {
	reading, cancel := context.WithTimeout(ctx, accountReadTimeout)
	defer cancel()
	var late []overdue
	var settled error
	messages, err := w.read(reading, a, now, rows, own)
	if err == nil {
		late, settled = w.settle(ctx, identityID, now, rows, messages, t, func(f Follow, about *Told) {
			// What someone wrote is told whether this can be read or not.
			anchor, err := anchorMessage(reading, w.Mail, f.Account, f.AnchorID)
			if err != nil {
				slog.Warn("mail follow-ups: a mail to tell of could not be read", "follow_id", f.ID, "class", errorClass(err))
			}
			about.about(anchor, own)
		})
		late, err = w.anchored(reading, late, own)
	}
	switch {
	// The run ending is not the account's failure.
	case ctx.Err() != nil:
		return errors.Join(settled, ctx.Err())
	case err != nil:
		// The class alone: an error's text may carry an address or a mail's words.
		slog.Warn("mail follow-ups: an account could not be read", "class", errorClass(err), "provider", a.Provider)
		settled = errors.Join(settled, w.unreadable(ctx, identityID, now, a, rows, t))
	case slices.ContainsFunc(rows, func(f Follow) bool { return !f.FailingSince.IsZero() }):
		settled = errors.Join(settled, w.Store.ClearFailing(ctx, identityID, a.ID))
	}
	return errors.Join(settled, w.expire(ctx, identityID, late, t))
}

// lists is the person's accounts and addresses. A server that hangs is cut as an account's read is.
func (w *Watch) lists(ctx context.Context) ([]gofermail.Account, map[string]bool, error) {
	ctx, cancel := context.WithTimeout(ctx, accountReadTimeout)
	defer cancel()
	accounts, err := gofermail.Accounts(ctx, w.Mail)
	if err != nil {
		return nil, nil, err
	}
	own, err := ownAddresses(ctx, w.Mail, accounts)
	return accounts, own, err
}

// unlisted starts, or runs on in, the outage of every account, for the lists failed with cause. It is
// one sentence, told when the first account is due for it and then at most every outageEvery. The run
// fails with cause for as long as there is nothing to tell.
func (w *Watch) unlisted(ctx context.Context, identityID string, now time.Time, cause error, t *told) error {
	slog.Warn("mail follow-ups: the accounts could not be listed", "class", errorClass(cause))
	t.unread = append(t.unread, "all")
	tell, err := w.Store.FailLists(ctx, identityID, now, now.Add(-outageAfter), now.Add(-outageEvery))
	if !tell {
		return errors.Join(cause, err)
	}
	t.outages = append(t.outages, Told{Case: CaseUnreadAll})
	return nil
}

var errAccountNotSyncing = errors.New("the account is not syncing")

// errorClass is why the mail was not read, in words that carry nothing of the mail's.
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
	return Since(ctx, w.Mail, a.ID, lines, own, wantSent)
}

// missing is an account the list of accounts lacks. Its open follow-ups run the outage's clock, and
// are dropped once it has run for outageAfter: an answer short of an account for a moment drops
// nothing. A clock that ran while no account could be listed starts again. An expired one has nothing
// left to lose.
func (w *Watch) missing(ctx context.Context, identityID string, now time.Time, rows []Follow, t *told) error {
	if slices.ContainsFunc(rows, func(f Follow) bool { return f.ListsFailed }) {
		if err := w.Store.ClearFailing(ctx, identityID, rows[0].Account); err != nil {
			return err
		}
		return w.Store.MarkFailing(ctx, identityID, rows[0].Account, now)
	}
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
			t.lose(f, "account gone", CaseAccountGone)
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
		outage := Told{Case: CaseUnread}
		if a.Provider == "gmail" || a.Provider == "outlook" {
			outage.Provider = kind
		}
		if !slices.Contains(t.outages, outage) {
			t.outages = append(t.outages, outage)
		}
	}
	return err
}

func (w *Watch) now() time.Time {
	if w.Now == nil {
		return time.Now().UTC()
	}
	return w.Now()
}
