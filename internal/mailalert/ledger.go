package mailalert

import (
	"context"
	"time"
)

// Verdict is what a tick decided about one mail.
type Verdict string

// The verdicts a ledger row holds (migrations 0175, 0179 and 0182). Seen is a mail that was in the
// inbox when the alerts were switched on; Unjudged one whose context or text could not be read, asked
// again by the next tick; BaselineCap and BaselineCapAlerted a mail the baseline decided past the
// day's decision calls, quiet and alerted; BaselineRejected and BaselineRejectedAlerted one the
// baseline decided because the route refused its question, or answered it with nothing to act on.
const (
	VerdictSeen                    Verdict = "seen"
	VerdictSkippedList             Verdict = "skipped_list"
	VerdictQuiet                   Verdict = "quiet"
	VerdictAlerted                 Verdict = "alerted"
	VerdictUnjudged                Verdict = "unjudged"
	VerdictDropped                 Verdict = "dropped"
	VerdictBaselineCap             Verdict = "baseline_cap"
	VerdictBaselineCapAlerted      Verdict = "baseline_cap_alerted"
	VerdictBaselineRejected        Verdict = "baseline_rejected"
	VerdictBaselineRejectedAlerted Verdict = "baseline_rejected_alerted"
)

// Stretch is a run of failures: since when, and the cause it began with.
type Stretch struct {
	Since time.Time
	Cause string
}

// Key is a mail across the identity's accounts: Gofer's account and message ids.
type Key struct{ Account, MessageID string }

// Row is one mail a tick read and what it decided. Probability and Threshold are nil when no model
// was asked; Text is empty for a mail whose text was never read.
type Row struct {
	Key
	Received    time.Time
	Verdict     Verdict
	Probability *float64
	Threshold   *float64
	Reason      string
	Text        Text
}

// Ledger is every mail an identity's alerts read. Seen answers which keys a tick already settled;
// Record writes rows, never rewriting a settled one, and adds the learned accounts to the known
// ones in the same write, and returns the refs of the rows it wrote. Known is the accounts whose
// inbox the alerts already settled once: an account they do not know has a backlog, not news.
// Scored is the mail the person marked that the model gave a probability, which the threshold is
// tuned on. Fail notes a tick that failed for cause, and returns the stretch it belongs to and
// whether it is the one that tells the alarm: the failures have run for after, and no tick has told
// it yet. ClearFailing ends the stretch if it began with one of causes.
// FailAccounts keeps each account that cannot be read with its own start, forgets those that read
// again, and returns those whose hour has run out and were not named yet; DeferTags makes
// the day's tag pass due again at retryAt.
type Ledger interface {
	Seen(ctx context.Context, identityID string, keys []Key) (map[Key]bool, error)
	Record(ctx context.Context, identityID string, rows []Row, learned []string) (map[Key]int64, error)
	Known(ctx context.Context, identityID string) (map[string]bool, error)
	Pool(ctx context.Context, identityID string, since time.Time) ([]Marked, error)
	TakeModelCall(ctx context.Context, identityID string, day time.Time) (bool, error)
	MarkTagged(ctx context.Context, identityID string, keys []Key) error
	DropUnjudged(ctx context.Context, identityID string, before time.Time) (int, error)
	Fail(ctx context.Context, identityID string, now time.Time, after time.Duration, cause string) (Stretch, bool, error)
	ClearFailing(ctx context.Context, identityID string, causes []string) error
	FailAccounts(ctx context.Context, identityID string, now time.Time, after time.Duration, failing []string) ([]AccountAlarm, error)
	DeferTags(ctx context.Context, identityID string, retryAt time.Time) error
	Scored(ctx context.Context, identityID string, since time.Time) ([]Scored, error)
}
