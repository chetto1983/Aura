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
// through Gofer, leaves out what the ledger already settled, and alerts on what the decision model
// judges important (spec, Design). Zone is the identity's time zone, which a late mail's age and
// the day's call cap are told in; nil reads UTC. Decide is the model's route, nil when it is off:
// then the baseline decides. Settings is the person's criterion, arms and threshold, the defaults
// when nil; Memory and Documents are the context arms' lookups, read only when the person switched
// them on.
type Watch struct {
	Mail              Caller
	CRM               CRM
	Ledger            Ledger
	Now               func() time.Time
	Zone              func(ctx context.Context, identityID string) *time.Location
	Decide            Decider
	Settings          SettingsStore
	Memory, Documents ArmLookup
}

// Outcome is what one tick tells: Notice is the alert, empty when there is none, Buttons the
// person's answers on it, and Summary the counts for the run's ledger, never a sender, a subject or
// an address.
type Outcome struct {
	Notice, Summary string
	Buttons         []Button
}

// alert is one alerted row with its account's provider, which the notice names it by, and the ref
// its row was written under, which its answer buttons carry.
type alert struct {
	row  Row
	kind string
	ref  int64
}

// tally counts one tick's mail for its summary: asked is the decision calls started, capped the mail
// the baseline decided past the day's cap, dropped the mail no tick could judge in two days, tags the
// day's tag pass when it ran, and retune the threshold the person's marks moved to, or "failed".
type tally struct {
	inbox, fresh, alerted, quiet, list, unjudged, asked, capped, dropped int
	tags, retune, model, down                                            string
	failing                                                              []string
}

// count tallies a judged row. An alert is counted by Tick from the rows it wrote: one another tick
// settled first was told there, not here.
func (t *tally) count(row Row, alerted bool) {
	switch {
	case row.Verdict == VerdictSkippedList:
		t.list++
	case row.Verdict == VerdictUnjudged:
		t.unjudged++
	case !alerted:
		t.quiet++
	}
	if row.Verdict == VerdictBaselineCap || row.Verdict == VerdictBaselineCapAlerted {
		t.capped++
	}
}

func (t tally) String() string {
	failing := "none"
	if len(t.failing) > 0 {
		failing = strings.Join(t.failing, ", ")
	}
	var optional strings.Builder
	for _, field := range []struct{ name, value string }{{"tags", t.tags}, {"retune", t.retune}, {"model", t.model}, {"down", t.down}} {
		if field.value != "" {
			optional.WriteString(" " + field.name + "=" + field.value)
		}
	}
	return fmt.Sprintf("inbox=%d new=%d alerted=%d quiet=%d skipped_list=%d unjudged=%d asked=%d capped=%d dropped=%d%s failing=%s",
		t.inbox, t.fresh, t.alerted, t.quiet, t.list, t.unjudged, t.asked, t.capped, t.dropped, optional.String(), failing)
}

// Tick judges the inbox mail the ledger has not settled. Every row is written before the notice is
// built, so a crash after the write loses that alert and never sends it twice (Review Focus 1). A
// mail that could not be judged is written unjudged: the next tick asks again, and the first tick
// past its two days drops it. Once the rows are written only a tick that could do nothing else, and
// has no notice to tell, ends with ErrUnreachable: the dispatcher drops the text of a failed run.
func (w *Watch) Tick(ctx context.Context, identityID string) (Outcome, error) {
	ctx, err := scoped(ctx, identityID)
	if err != nil {
		return Outcome{}, err
	}
	now := w.now()
	if err := w.Ledger.Prune(ctx, identityID, now.Add(-ledgerKeep)); err != nil {
		return Outcome{}, err
	}
	dropped, err := w.Ledger.DropUnjudged(ctx, identityID, now.Add(-inboxLookback))
	if err != nil {
		return Outcome{}, err
	}
	t := tally{dropped: dropped}
	m, err := w.model(ctx, identityID, now, &t)
	if err != nil {
		return Outcome{}, err
	}
	read, err := inboxSince(ctx, w.Mail, now.Add(-inboxLookback))
	if err == nil && ctx.Err() != nil {
		// A Gofer that hangs ends every read at the run's deadline, as a failure of each account.
		err = ctx.Err()
	}
	if err != nil {
		return w.unreachable(ctx, identityID, now, &t, err)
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
	t.inbox, t.fresh, t.failing = len(read.mails), len(fresh), kinds(read.failed)
	rows, alerts := w.judge(ctx, fresh, m, &t)
	write, cancel := settleContext(ctx)
	defer cancel()
	refs, err := w.settle(write, identityID, append(rows, seenRows(backlog)...), learned)
	if err != nil {
		return Outcome{}, err
	}
	told := written(alerts, refs)
	t.alerted = len(told)
	loc := w.zone(write, identityID)
	alarm, transient := w.failures(write, identityID, now, loc, read, m)
	out := Outcome{
		Notice:  join(notice(told, now, loc), w.accountAlarms(write, identityID, now, loc, read.failed), alarm),
		Buttons: answers(told),
	}
	out.Summary = t.String()
	if transient != "" && out.Notice == "" {
		return out, fmt.Errorf("%w (%s)", ErrUnreachable, transient)
	}
	return out, nil
}

// written is the alerts whose rows this tick wrote, each with its ref. A row another tick settled
// first was told by that tick, so it is not told twice.
func written(alerts []alert, refs map[Key]int64) []alert {
	var out []alert
	for _, a := range alerts {
		if ref, ok := refs[a.row.Key]; ok {
			a.ref = ref
			out = append(out, a)
		}
	}
	return out
}

// settleContext is ctx while the run lives; once it has ended, a short one past it, so the
// verdicts already reached are written rather than asked again (m1).
func settleContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx.Err() == nil {
		return ctx, func() {}
	}
	return context.WithTimeout(context.WithoutCancel(ctx), settleGrace)
}

// settle writes the rows, then learns the accounts, and returns the refs of the rows it wrote. An
// account whose backlog was written but which was not learned is settled again by the next tick, its
// news with it, so a failed Learn fails the tick and tells nothing.
func (w *Watch) settle(ctx context.Context, identityID string, rows []Row, learned []string) (map[Key]int64, error) {
	refs, err := w.Ledger.Record(ctx, identityID, rows)
	if err != nil || len(learned) == 0 {
		return refs, err
	}
	return refs, w.Ledger.Learn(ctx, identityID, learned)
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
	_, err = w.settle(ctx, identityID, seenRows(read.mails), read.read)
	return err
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
