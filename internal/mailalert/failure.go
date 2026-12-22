package mailalert

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/decide"
	"github.com/chetto1983/aura/internal/gofermail"
)

const (
	// failingAlarmAfter is how long Gofer, an account or the model may keep failing before one alarm
	// says so (spec, Failures; operator, 2026-12-19). It is the hour the retired PIM watch used.
	failingAlarmAfter = time.Hour
	// tagRetryAfter is when a tag pass that failed is tried again: not at the next tick, which would
	// re-read two months of mail every five minutes while Gofer is down.
	tagRetryAfter = time.Hour
)

// tagPassBudget is the time the day's tag pass has inside the tick's own: it reads the mail of
// sixty days and must leave the judging its share of the run. A var so a test can shorten it.
var tagPassBudget = time.Minute

// ErrUnreachable is a tick that could not read the mail or ask the model. It is transient: the next
// tick reads the same two days, and the scheduler does not count the task as failing (a mail alert
// is not a pausable kind) nor tell the run's error (the handler keeps it off the push).
var ErrUnreachable = errors.New("the mail or the decision model is unreachable")

// The three things a global alarm can say cannot be done: read the mail, weigh it (its Sent search,
// its text or an arm), or ask the model.
const (
	causeMail    = "mail"
	causeContext = "context"
	causeModel   = "model"
)

// Causes is every cause a stretch of failures can begin with: clearing them all ends any stretch.
func Causes() []string { return []string{causeMail, causeContext, causeModel} }

// AccountAlarm is an account that has not been readable since Since, and is named once.
type AccountAlarm struct {
	Account string
	Since   time.Time
}

// sinceText is when a failure began, in the person's zone: the time alone on the tick's day, else
// the day and the time. It is told when the notice is, which quiet hours may hold back.
func sinceText(since, now time.Time, loc *time.Location) string {
	at, today := since.In(loc), now.In(loc)
	if at.Year() == today.Year() && at.YearDay() == today.YearDay() {
		return "dalle " + at.Format("15:04")
	}
	return "dal " + at.Format("02/01") + " alle " + at.Format("15:04")
}

func alarmText(cause string, since, now time.Time, loc *time.Location) string {
	what := "leggere la posta"
	switch cause {
	case causeModel:
		what = "chiedere al modello"
	case causeContext:
		what = "valutare la posta (contesto non disponibile)"
	}
	return "Non riesco a " + what + " " + sinceText(since, now, loc)
}

// accountAlarmText names the account by its provider, never its address. Gofer cannot tell a
// sign-in that needs the person from any other failure, so the person is asked only after the hour.
func accountAlarmText(kind string, since, now time.Time, loc *time.Location) string {
	return "Non riesco a leggere l'account " + gofermail.ProviderName(kind) + " " + sinceText(since, now, loc) +
		": se continua, riautorizzalo in Posta"
}

// join puts the notice's parts, the alerts first, in paragraphs.
func join(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, "\n\n")
}

// unreachable ends a tick that could do nothing for cause: Gofer could not be read, or ran out of
// time, or the decision route could not be read. The failure is noted on a context that outlives the
// run, so a Gofer that hangs to the deadline still starts its hour. One that cannot be noted fails
// the tick plainly, and the alarm is told by the tick that claims it, which ends well so the
// scheduler tells it (a failed run's text is held back).
func (w *Watch) unreachable(ctx context.Context, identityID string, now time.Time, t *tally, cause string, err error) (Outcome, error) {
	write, cancel := settleContext(ctx)
	defer cancel()
	stretch, alarm, ferr := w.Ledger.Fail(write, identityID, now, failingAlarmAfter, cause)
	if ferr != nil {
		return Outcome{}, ferr
	}
	t.down = cause
	out := Outcome{Summary: t.String()}
	if alarm {
		out.Notice = alarmText(stretch.Cause, stretch.Since, now, w.zone(write, identityID))
		return out, nil
	}
	return out, fmt.Errorf("%w (%s): %w", ErrUnreachable, cause, err)
}

// RouteUnreadable ends a tick whose decision route could not be read, before any mail is read: the
// baseline must not settle a mail in the model's place. It counts for the model's hour (I3).
func (w *Watch) RouteUnreadable(ctx context.Context, identityID string, err error) (Outcome, error) {
	ctx, serr := scoped(ctx, identityID)
	if serr != nil {
		return Outcome{}, serr
	}
	return w.unreachable(ctx, identityID, w.now(), &tally{}, causeModel, fmt.Errorf("decision route: %w", err))
}

// reach is how far a tick's fresh mail got: gathered the mails whose context, text and arms were
// had, missed those a live run could not have them for.
type reach struct{ gathered, missed int }

// failing is the cause a tick that read the mail failed for, "" when it did not: the model asked and
// never answering, a refusal of one mail included (Ruling 13), or fresh mail none of which could be
// weighed (I3).
func failing(m *model, r reach) string {
	switch {
	case m != nil && m.failures > 0 && m.answered == 0:
		return causeModel
	case r.missed > 0 && r.gathered == 0:
		return causeContext
	}
	return ""
}

// working is the causes a tick that read the mail showed working: the mail when Gofer answered for
// an account or had none to answer for, the context when a mail was weighed, the model when it
// answered or the route is off. A capped tick, or one with nothing to ask, shows nothing of the model.
func working(read accountsRead, m *model, r reach) []string {
	var causes []string
	if len(read.read) > 0 || len(read.failed) == 0 {
		causes = append(causes, causeMail)
	}
	if r.gathered > 0 {
		causes = append(causes, causeContext)
	}
	if m == nil || m.answered > 0 {
		causes = append(causes, causeModel)
	}
	return causes
}

// failures settles the global clock of a tick that read the mail. A stretch whose first cause the
// tick showed working ends; a failing tick then starts a stretch or runs on in one, which keeps the
// cause it began with (m8). It returns the alarm to tell, and the cause when the tick could do
// nothing more than fail transiently. The rows are written by now, so a ledger that cannot keep the
// clock only logs it: the clock runs from the next tick, and the person's alerts are not held for it.
func (w *Watch) failures(ctx context.Context, identityID string, now time.Time, loc *time.Location, read accountsRead, m *model, r reach) (alarm, transient string) {
	cause := failing(m, r)
	transient = cause
	if len(read.read) == 0 && len(read.failed) > 0 {
		transient = causeMail
	}
	if ended := working(read, m, r); len(ended) > 0 {
		if err := w.Ledger.ClearFailing(ctx, identityID, ended); err != nil {
			slog.Warn("mail alerts: the failure could not be cleared", "error", err)
		}
	}
	if cause == "" {
		return "", transient
	}
	stretch, told, err := w.Ledger.Fail(ctx, identityID, now, failingAlarmAfter, cause)
	if err != nil {
		slog.Warn("mail alerts: the failure could not be noted", "error", err)
		return "", transient
	}
	if told {
		alarm = alarmText(stretch.Cause, stretch.Since, now, loc)
	}
	return alarm, transient
}

// accountAlarms keeps the accounts that cannot be read, each with its own hour, and tells those
// whose hour has run out once. Gofer's sync_error and a read that failed are the same here: neither
// says what to do about it. An account that reads again is forgotten, so a later failure starts a
// new hour. It runs after the rows are written, so a ledger that cannot keep it only logs: the
// accounts are counted again by the next tick.
func (w *Watch) accountAlarms(ctx context.Context, identityID string, now time.Time, loc *time.Location, failed []AccountError) string {
	ids := make([]string, 0, len(failed))
	for _, f := range failed {
		ids = append(ids, f.Account)
	}
	due, err := w.Ledger.FailAccounts(ctx, identityID, now, failingAlarmAfter, ids)
	if err != nil {
		slog.Warn("mail alerts: the accounts that cannot be read could not be noted", "error", err)
		return ""
	}
	var lines []string
	for _, a := range due {
		for _, f := range failed {
			if f.Account == a.Account {
				lines = append(lines, accountAlarmText(f.Kind, a.Since, now, loc))
				break
			}
		}
	}
	return strings.Join(lines, "\n")
}

// answer asks the route and counts what came back. A call that fails on a run that has ended is not
// the model's failure. Every other failure counts for the clock; one that is not a refusal of this
// one question is the route's, and the tick asks no more (Ruling 13).
func (m *model) answer(ctx context.Context, state string, q decide.Question) (float64, error) {
	got, err := m.decide(ctx, state, q)
	if err == nil {
		var p float64
		if p, err = alertProbability(got); err == nil {
			m.answered++
			return p, nil
		}
	}
	if ctx.Err() == nil {
		m.failures++
		m.class = decide.ErrorClass(err)
		m.down = m.down || !decide.RequestRefused(err)
	}
	return 0, err
}
