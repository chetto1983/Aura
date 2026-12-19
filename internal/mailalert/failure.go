package mailalert

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/decide"
)

const (
	// failingAlarmAfter is how long the mail or the model may keep failing before one alarm says so
	// (spec, Failures). It is the PIM watch's hour, moved here: plan 3 deletes that package.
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

// The two things an alarm can say cannot be done.
const (
	causeMail  = "mail"
	causeModel = "model"
)

func alarmText(cause string) string {
	if cause == causeModel {
		return "Non riesco a chiedere al modello da un'ora"
	}
	return "Non riesco a leggere la posta da un'ora"
}

// reauthNotice names, once, each kind of account that newly needs the person: by its provider, never
// by its address.
func reauthNotice(failed []AccountError, named []string) string {
	var lines []string
	seen := map[string]bool{}
	for _, f := range failed {
		if !f.Reauth || seen[f.Kind] || !slices.Contains(named, f.Account) {
			continue
		}
		seen[f.Kind] = true
		lines = append(lines, "Riautorizza l'account "+providerName(f.Kind)+" in Posta: non riesco a leggerlo")
	}
	return strings.Join(lines, "\n")
}

// reauthAccounts is the ids of the accounts Gofer says need the person.
func reauthAccounts(failed []AccountError) []string {
	ids := []string{}
	for _, f := range failed {
		if f.Reauth {
			ids = append(ids, f.Account)
		}
	}
	return ids
}

// unreadable is whether an account failed for a reason that may clear by itself.
func unreadable(failed []AccountError) bool {
	for _, f := range failed {
		if !f.Reauth {
			return true
		}
	}
	return false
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

// unreachable ends a tick that could not read the mail. The failure is noted before anything is
// said: one that cannot be noted fails the tick plainly, and the alarm is told by the tick that
// claims it, which ends well so the scheduler tells it (a failed run's text is held back).
func (w *Watch) unreachable(ctx context.Context, identityID string, now time.Time, t *tally, cause error) (Outcome, error) {
	alarm, err := w.Ledger.Fail(ctx, identityID, now, failingAlarmAfter)
	if err != nil {
		return Outcome{}, err
	}
	t.down = causeMail
	out := Outcome{Summary: t.String()}
	if alarm {
		out.Notice = alarmText(causeMail)
		return out, nil
	}
	return out, fmt.Errorf("%w (%s): %w", ErrUnreachable, causeMail, cause)
}

// failures settles a tick that read the mail: the alarm to tell, and the cause when the tick could
// do nothing more than fail transiently, none when it read something.
// The rows are written by now, so a ledger that cannot keep the failure only logs it: the clock
// runs from the next tick, and the person's alerts are not held for it.
func (w *Watch) failures(ctx context.Context, identityID string, now time.Time, read accountsRead, m *model) (alarm, transient string) {
	cause := ""
	switch {
	case m.failing():
		cause = causeModel
	case unreadable(read.failed):
		cause = causeMail
	}
	if cause == "" {
		if err := w.Ledger.ClearFailing(ctx, identityID); err != nil {
			slog.Warn("mail alerts: the failure could not be cleared", "error", err)
		}
		return "", ""
	}
	told, err := w.Ledger.Fail(ctx, identityID, now, failingAlarmAfter)
	if err != nil {
		slog.Warn("mail alerts: the failure could not be noted", "error", err)
		return "", ""
	}
	if told {
		alarm = alarmText(cause)
	}
	if cause == causeModel || len(read.read) == 0 {
		transient = cause
	}
	return alarm, transient
}

// failing is whether the model was asked this tick and never answered: a tick that got one answer
// has a model that works, and the mail it failed on waits for the next tick.
func (m *model) failing() bool { return m != nil && m.failures > 0 && m.answered == 0 }

// answer asks the route and counts what came back. A call that fails on a run that has ended is not
// the model's failure; one whose answer is not a probability is, by its class "malformed".
func (m *model) answer(ctx context.Context, state string, q decide.Question) (float64, error) {
	got, err := m.decide(ctx, state, q)
	class := ""
	if err != nil {
		class = decide.ErrorClass(err)
	} else if p, perr := alertProbability(got); perr == nil {
		m.answered++
		return p, nil
	} else {
		err, class = perr, "malformed"
	}
	if ctx.Err() == nil {
		m.failures++
		m.class = class
	}
	return 0, err
}
