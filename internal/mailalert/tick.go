package mailalert

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/identityctx"
)

// ledgerKeep is how long a ledger row is kept: the two months plan 1 measured the examples on.
const ledgerKeep = 60 * 24 * time.Hour

// Watch is one identity's important-mail alerts: each tick reads the inbox of the last two days
// through Gofer, leaves out what the ledger already settled, and alerts on what the baseline
// judges important (spec, Design). Zone is the identity's time zone, which a late mail's age is
// told in; nil reads UTC.
type Watch struct {
	Mail   Caller
	CRM    CRM
	Ledger Ledger
	Now    func() time.Time
	Zone   func(ctx context.Context, identityID string) *time.Location
}

// Outcome is what one tick tells: Notice is the alert, empty when there is none, and Summary the
// counts for the run's ledger, never a sender, a subject or an address.
type Outcome struct{ Notice, Summary string }

// alert is one alerted row with its account's provider, which the notice names it by.
type alert struct {
	row  Row
	kind string
}

// tally counts one tick's mail for its summary.
type tally struct {
	inbox, fresh, alerted, quiet, list, unjudged int
	failing                                      []string
}

func (t tally) String() string {
	failing := "none"
	if len(t.failing) > 0 {
		failing = strings.Join(t.failing, ", ")
	}
	return fmt.Sprintf("inbox=%d new=%d alerted=%d quiet=%d skipped_list=%d unjudged=%d failing=%s",
		t.inbox, t.fresh, t.alerted, t.quiet, t.list, t.unjudged, failing)
}

// Tick judges the inbox mail the ledger has not settled. Every row is written before the notice is
// built, so a crash after the write loses that alert and never sends it twice (Review Focus 1). A
// mail whose context or text could not be read is not written: the next tick asks again.
func (w *Watch) Tick(ctx context.Context, identityID string) (Outcome, error) {
	ctx, err := scoped(ctx, identityID)
	if err != nil {
		return Outcome{}, err
	}
	now := w.now()
	if err := w.Ledger.Prune(ctx, identityID, now.Add(-ledgerKeep)); err != nil {
		return Outcome{}, err
	}
	read, err := inboxSince(ctx, w.Mail, now.Add(-inboxLookback))
	if err != nil {
		return Outcome{}, err
	}
	known, err := w.Ledger.Known(ctx, identityID)
	if err != nil {
		return Outcome{}, err
	}
	mails, backlog, learned := splitUnknown(read, known)
	fresh, err := w.unsettled(ctx, identityID, mails)
	if err != nil {
		return Outcome{}, err
	}
	t := tally{inbox: len(read.mails), fresh: len(fresh), failing: kinds(read.failed)}
	rows, alerts, err := w.judge(ctx, fresh, &t)
	if err != nil {
		return Outcome{}, err
	}
	if err := w.settle(ctx, identityID, append(rows, seenRows(backlog)...), learned); err != nil {
		return Outcome{}, err
	}
	return Outcome{Notice: notice(alerts, now, w.zone(ctx, identityID)), Summary: t.String()}, nil
}

// settle writes the rows, then learns the accounts. An account whose backlog was written but which
// was not learned is settled again by the next tick, its news with it, so a failed Learn fails the
// tick and tells nothing.
func (w *Watch) settle(ctx context.Context, identityID string, rows []Row, learned []string) error {
	if err := w.Ledger.Record(ctx, identityID, rows); err != nil {
		return err
	}
	if len(learned) == 0 {
		return nil
	}
	return w.Ledger.Learn(ctx, identityID, learned)
}

// splitUnknown takes out the mail of the accounts the alerts do not know yet, an account added
// after the switch-on (I4): its two days are a backlog to settle, not news to judge.
func splitUnknown(read accountsRead, known map[string]bool) (mails, backlog []Mail, learned []string) {
	for _, account := range read.read {
		if !known[account] {
			learned = append(learned, account)
		}
	}
	for _, m := range read.mails {
		if known[m.Account] {
			mails = append(mails, m)
		} else {
			backlog = append(backlog, m)
		}
	}
	return mails, backlog, learned
}

func seenRows(mails []Mail) []Row {
	rows := make([]Row, 0, len(mails))
	for _, m := range mails {
		rows = append(rows, Row{Key: m.ledgerKey(), Received: m.Received, Verdict: VerdictSeen})
	}
	return rows
}

// MarkSeen settles the inbox of the last two days, so switching the alerts on does not alert the
// backlog (spec, Switching it on), and learns every account it read, an empty one too, so that
// account's first mail is news. An account that cannot be read fails it.
func (w *Watch) MarkSeen(ctx context.Context, identityID string) error {
	ctx, err := scoped(ctx, identityID)
	if err != nil {
		return err
	}
	read, err := inboxSince(ctx, w.Mail, w.now().Add(-inboxLookback))
	if err != nil {
		return err
	}
	if len(read.failed) > 0 {
		return fmt.Errorf("%d accounts could not be read (%v)", len(read.failed), kinds(read.failed))
	}
	return w.settle(ctx, identityID, seenRows(read.mails), read.read)
}

// scoped puts the identity on ctx, so every Gofer and CRM call runs on that person's session.
func scoped(ctx context.Context, identityID string) (context.Context, error) {
	if identityID == "" {
		return nil, errors.New("mail alerts need an identity")
	}
	return identityctx.WithIdentityID(ctx, identityID), nil
}

func (w *Watch) now() time.Time {
	if w.Now == nil {
		return time.Now().UTC()
	}
	return w.Now()
}

func (w *Watch) zone(ctx context.Context, identityID string) *time.Location {
	if w.Zone == nil {
		return time.UTC
	}
	if loc := w.Zone(ctx, identityID); loc != nil {
		return loc
	}
	return time.UTC
}

func (m Mail) ledgerKey() Key { return Key{Account: m.Account, MessageID: m.ID} }

// unsettled is the mails the ledger has no settled row for.
func (w *Watch) unsettled(ctx context.Context, identityID string, mails []Mail) ([]Mail, error) {
	if len(mails) == 0 {
		return nil, nil
	}
	keys := make([]Key, 0, len(mails))
	for _, m := range mails {
		keys = append(keys, m.ledgerKey())
	}
	seen, err := w.Ledger.Seen(ctx, identityID, keys)
	if err != nil {
		return nil, err
	}
	var out []Mail
	for _, m := range mails {
		if !seen[m.ledgerKey()] {
			out = append(out, m)
		}
	}
	return out, nil
}

// judge decides each fresh mail with the baseline. List mail is skipped before any lookup. A mail
// whose context or text cannot be read is counted unjudged and left out of the rows; a done
// context ends the tick, since every later call would fail the same way.
func (w *Watch) judge(ctx context.Context, fresh []Mail, t *tally) ([]Row, []alert, error) {
	g := NewGatherer(w.Mail, w.CRM)
	var rows []Row
	var alerts []alert
	for _, m := range fresh {
		row := Row{Key: m.ledgerKey(), Received: m.Received}
		if m.Bulk {
			row.Verdict = VerdictSkippedList
			rows = append(rows, row)
			t.list++
			continue
		}
		x, err := g.Gather(ctx, m)
		if err == nil {
			row.Text, err = ReadText(ctx, w.Mail, m)
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			t.unjudged++
			continue
		}
		row.Reason = reasonLine(x)
		row.Verdict = VerdictQuiet
		if Baseline(x) {
			row.Verdict = VerdictAlerted
			alerts = append(alerts, alert{row: row, kind: m.Kind})
			t.alerted++
		} else {
			t.quiet++
		}
		rows = append(rows, row)
	}
	return rows, alerts, nil
}
