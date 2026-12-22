package mailfollow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"
	"github.com/chetto1983/aura/internal/identityctx"
)

const (
	// lineBehind is how old a watched row's line may grow before the sweep moves it to lineKept ago,
	// so a follow-up that waits for weeks does not have the sweep page through weeks of mail.
	lineBehind = 72 * time.Hour
	lineKept   = 48 * time.Hour
	// outageAfter is how long an account may fail to read before the person is told, and
	// outageEvery how often at most.
	outageAfter = time.Hour
	outageEvery = 24 * time.Hour
	// noticeItems is how many follow-ups one notice lists; the rest are counted.
	noticeItems = 10
)

// accountReadTimeout is gofermail.AccountReadTimeout, a var so a test can shorten it.
var accountReadTimeout = gofermail.AccountReadTimeout

// follows is what the sweep needs of *Store.
type follows interface {
	List(ctx context.Context, identityID string, closedSince time.Time) ([]Follow, error)
	Transition(ctx context.Context, identityID string, id int64, from, to State, deadline, lineAt time.Time) (bool, error)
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
	Now   func() time.Time
}

// Outcome is what one sweep tells: Notice is what the person reads, empty when there is nothing, and
// Summary the counts for the run's ledger, never a sender, a subject or an address.
type Outcome struct {
	Notice, Summary string
}

// told is what one sweep has to say: a line per follow-up that closed, a sentence per account it
// could not read, and the counts.
type told struct {
	items, outages, unread  []string
	open, answered, removed int
}

func (t told) notice() string {
	lines := slices.Clone(t.items[:min(len(t.items), noticeItems)])
	if len(lines) > 1 {
		for i := range lines {
			lines[i] = strconv.Itoa(i+1) + ". " + lines[i]
		}
	}
	if rest := len(t.items) - len(lines); rest > 0 {
		lines = append(lines, fmt.Sprintf("e altre %d", rest))
	}
	var parts []string
	for _, part := range [][]string{lines, t.outages} {
		if len(part) > 0 {
			parts = append(parts, strings.Join(part, "\n"))
		}
	}
	return strings.Join(parts, "\n\n")
}

func (t told) summary() string {
	unread := "none"
	if len(t.unread) > 0 {
		slices.Sort(t.unread)
		unread = strings.Join(slices.Compact(t.unread), ",")
	}
	return fmt.Sprintf("open=%d answered=%d removed=%d unread=%s", t.open, t.answered, t.removed, unread)
}

// Tick tells who wrote in the followed conversations since their lines, and forgets the follow-ups
// closed long ago. Every state change is a swap made before its line is written, so two ticks, or a
// tick and a stop, never tell one twice. A sweep with something to tell ends well whatever failed
// after: the text of a failed run is not pushed, and the row has already moved.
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
	var open []Follow
	stale := false
	for _, f := range rows {
		switch {
		case f.State == StateOpen:
			open = append(open, f)
		case !f.ChangedAt.After(now.Add(-ClosedKept)):
			stale = true
		}
	}
	t := told{open: len(open)}
	if len(open) > 0 {
		err = w.sweep(ctx, identityID, now, open, &t)
	}
	if stale && err == nil {
		err = w.Store.Prune(ctx, identityID, now.Add(-ClosedKept))
	}
	out := Outcome{Notice: t.notice(), Summary: t.summary()}
	if err != nil && out.Notice != "" {
		slog.Warn("mail follow-ups: the sweep told what it could", "error", err)
		out.Summary += " failed=store"
		return out, nil
	}
	return out, err
}

// sweep reads each account of the open rows once. It changes nothing unless the accounts and the
// person's addresses could be listed.
func (w *Watch) sweep(ctx context.Context, identityID string, now time.Time, open []Follow, t *told) error {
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
	for _, f := range open {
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
			failed = append(failed, w.remove(ctx, identityID, rows, t))
			continue
		}
		messages, err := w.read(ctx, accounts[i], rows, own)
		switch {
		// The run ending is not the account's failure.
		case ctx.Err() != nil:
			return errors.Join(append(failed, ctx.Err())...)
		case err != nil:
			failed = append(failed, w.unreadable(ctx, identityID, now, accounts[i], rows, t))
		default:
			failed = append(failed, w.settle(ctx, identityID, now, rows, messages, t))
		}
	}
	return errors.Join(failed...)
}

var errAccountNotSyncing = errors.New("the account is not syncing")

// read is what arrived in rows' conversations. An account Gofer does not sync, or could not sync,
// holds stale mail: it is unreadable, not quiet.
func (w *Watch) read(ctx context.Context, a gofermail.Account, rows []Follow, own map[string]bool) ([]Message, error) {
	if !a.MailSync || a.SyncError != "" {
		return nil, errAccountNotSyncing
	}
	lines := make(map[string]time.Time, len(rows))
	for _, f := range rows {
		lines[f.ThreadID] = f.LineAt
	}
	ctx, cancel := context.WithTimeout(ctx, accountReadTimeout)
	defer cancel()
	return Since(ctx, w.Mail, a.ID, lines, own)
}

// settle closes the rows someone else wrote in, and moves the line of the others that fell behind.
func (w *Watch) settle(ctx context.Context, identityID string, now time.Time, rows []Follow, messages []Message, t *told) error {
	var failed []error
	if slices.ContainsFunc(rows, func(f Follow) bool { return !f.FailingSince.IsZero() }) {
		failed = append(failed, w.Store.ClearFailing(ctx, identityID, rows[0].Account))
	}
	for _, f := range rows {
		reply, ok := newestReply(messages, f)
		if !ok {
			if f.LineAt.Before(now.Add(-lineBehind)) {
				failed = append(failed, w.Store.MoveLine(ctx, identityID, f.ID, now.Add(-lineBehind), now.Add(-lineKept)))
			}
			continue
		}
		moved, err := w.Store.Transition(ctx, identityID, f.ID, StateOpen, StateAnswered, time.Time{}, reply.At)
		failed = append(failed, err)
		if moved {
			t.answered++
			t.items = append(t.items, fmt.Sprintf("«%s»: ha scritto %s.", subjectOf(f), reply.From))
		}
	}
	return errors.Join(failed...)
}

// newestReply is the latest message of f's conversation, past its line, that is not the person's own.
func newestReply(messages []Message, f Follow) (Message, bool) {
	var newest Message
	for _, m := range messages {
		if m.ThreadID == f.ThreadID && !m.Own && m.At.After(f.LineAt) && m.At.After(newest.At) {
			newest = m
		}
	}
	return newest, !newest.At.IsZero()
}

// remove drops the follow-ups of an account the person no longer has.
func (w *Watch) remove(ctx context.Context, identityID string, rows []Follow, t *told) error {
	var failed []error
	for _, f := range rows {
		moved, err := w.Store.Transition(ctx, identityID, f.ID, StateOpen, StateDropped, time.Time{}, time.Time{})
		failed = append(failed, err)
		if moved {
			t.removed++
			t.items = append(t.items, fmt.Sprintf("«%s»: non la seguo più, il suo account di posta è stato rimosso.", subjectOf(f)))
		}
	}
	return errors.Join(failed...)
}

// unreadable keeps rows open and starts, or runs on in, the account's outage. It is told after
// outageAfter and then at most every outageEvery, whichever row of the account it was told on.
func (w *Watch) unreadable(ctx context.Context, identityID string, now time.Time, a gofermail.Account, rows []Follow, t *told) error {
	kind := gofermail.ProviderName(a.Provider)
	t.unread = append(t.unread, kind)
	if err := w.Store.MarkFailing(ctx, identityID, a.ID, now); err != nil {
		return err
	}
	since, last := now, time.Time{}
	for _, f := range rows {
		if !f.FailingSince.IsZero() && f.FailingSince.Before(since) {
			since = f.FailingSince
		}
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
