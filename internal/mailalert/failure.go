package mailalert

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/decide"
)

const (
	// failingAlarmAfter is how long Gofer, an account or the model may keep failing before one alarm
	// says so (spec, Failures; operator, 2026-12-19). It is the PIM watch's hour, moved here: plan 3
	// deletes that package.
	failingAlarmAfter = time.Hour
	// tagRetryAfter is when a tag pass that failed is tried again: not at the next tick, which would
	// re-read two months of mail every five minutes while Gofer is down.
	tagRetryAfter = time.Hour
	// failsToStop is how many decision calls in a row may fail before the tick asks no more. One is
	// not enough: a route that rejects one mail, or one 502, would hold every mail after it for a
	// tick. Two in a row is the route, at two calls a tick while it is down (24 an hour).
	failsToStop = 2
)

// tagPassBudget is the time the day's tag pass has inside the tick's own: it reads the mail of
// sixty days and must leave the judging its share of the run. A var so a test can shorten it.
var tagPassBudget = time.Minute

// ErrUnreachable is a tick that could not read the mail or ask the model. It is transient: the next
// tick reads the same two days, and the scheduler does not count the task as failing (a mail alert
// is not a pausable kind) nor tell the run's error (the handler keeps it off the push).
var ErrUnreachable = errors.New("the mail or the decision model is unreachable")

// The two things a global alarm can say cannot be done.
const (
	causeMail  = "mail"
	causeModel = "model"
)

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
	if cause == causeModel {
		what = "chiedere al modello"
	}
	return "Non riesco a " + what + " " + sinceText(since, now, loc)
}

// accountAlarmText names the account by its provider, never its address. Gofer cannot tell a
// sign-in that needs the person from any other failure, so the person is asked only after the hour.
func accountAlarmText(kind string, since, now time.Time, loc *time.Location) string {
	return "Non riesco a leggere l'account " + providerName(kind) + " " + sinceText(since, now, loc) +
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

// unreachable ends a tick that could not read the mail, or that ran out of time doing it. The
// failure is noted on a context that outlives the run, so a Gofer that hangs to the deadline still
// starts its hour. One that cannot be noted fails the tick plainly, and the alarm is told by the
// tick that claims it, which ends well so the scheduler tells it (a failed run's text is held back).
func (w *Watch) unreachable(ctx context.Context, identityID string, now time.Time, t *tally, cause error) (Outcome, error) {
	write, cancel := settleContext(ctx)
	defer cancel()
	since, alarm, err := w.Ledger.Fail(write, identityID, now, failingAlarmAfter)
	if err != nil {
		return Outcome{}, err
	}
	t.down = causeMail
	out := Outcome{Summary: t.String()}
	if alarm {
		out.Notice = alarmText(causeMail, since, now, w.zone(write, identityID))
		return out, nil
	}
	return out, fmt.Errorf("%w (%s): %w", ErrUnreachable, causeMail, cause)
}

// failures settles the global clock of a tick that read the mail: it runs while the decision model
// fails, and ends when it does not. It returns the alarm to tell, and the cause when the tick could
// do nothing more than fail transiently, none when it read something. The rows are written by now,
// so a ledger that cannot keep the failure only logs it: the clock runs from the next tick, and the
// person's alerts are not held for it.
func (w *Watch) failures(ctx context.Context, identityID string, now time.Time, loc *time.Location, read accountsRead, m *model) (alarm, transient string) {
	if len(read.read) == 0 && len(read.failed) > 0 {
		transient = causeMail
	}
	if !m.failing() {
		if err := w.Ledger.ClearFailing(ctx, identityID); err != nil {
			slog.Warn("mail alerts: the failure could not be cleared", "error", err)
		}
		return "", transient
	}
	since, told, err := w.Ledger.Fail(ctx, identityID, now, failingAlarmAfter)
	if err != nil {
		slog.Warn("mail alerts: the failure could not be noted", "error", err)
		return "", ""
	}
	if told {
		alarm = alarmText(causeModel, since, now, loc)
	}
	return alarm, causeModel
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

// failing is whether the model was asked this tick and never answered: a tick that got one answer
// has a model that works, and the mail it failed on waits for the next tick.
func (m *model) failing() bool { return m != nil && m.failures > 0 && m.answered == 0 }

// answer asks the route and counts what came back. A call that fails on a run that has ended is not
// the model's failure; one whose answer is not a probability is, by its class "malformed", but it
// shows the route answering, so it breaks a streak rather than adding to it.
func (m *model) answer(ctx context.Context, state string, q decide.Question) (float64, error) {
	got, err := m.decide(ctx, state, q)
	class := ""
	if err != nil {
		class = decide.ErrorClass(err)
	} else if p, perr := alertProbability(got); perr == nil {
		m.answered++
		m.streak = 0
		return p, nil
	} else {
		err, class = perr, "malformed"
	}
	if ctx.Err() == nil {
		m.failures++
		m.class = class
		if class == "malformed" {
			m.streak = 0
		} else {
			m.streak++
		}
	}
	return 0, err
}
