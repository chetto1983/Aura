package mailalert

import (
	"context"
	"time"
)

// Verdict is what a tick decided about one mail.
type Verdict string

// The verdicts a ledger row holds (migrations 0175 and 0179). Seen is a mail that was in the inbox
// when the alerts were switched on; Unjudged one whose context or text could not be read, asked
// again by the next tick; BaselineCap and BaselineCapAlerted a mail the baseline decided past the
// day's decision calls, quiet and alerted.
const (
	VerdictSeen               Verdict = "seen"
	VerdictSkippedList        Verdict = "skipped_list"
	VerdictQuiet              Verdict = "quiet"
	VerdictAlerted            Verdict = "alerted"
	VerdictUnjudged           Verdict = "unjudged"
	VerdictDropped            Verdict = "dropped"
	VerdictBaselineCap        Verdict = "baseline_cap"
	VerdictBaselineCapAlerted Verdict = "baseline_cap_alerted"
)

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
// Record writes rows, never rewriting a settled one, and returns the refs of the rows it wrote;
// Prune drops rows of mail received before before. Scored is the mail the person marked that the
// model gave a probability, which the threshold is tuned on. Known is the accounts whose inbox the alerts already settled once, and Learn adds to
// them: an account they do not know has a backlog, not news. Fail notes a tick that could not read
// the mail or ask the model, and says since when, and whether it is the one that tells the alarm: the
// failures have run for after, and no tick has told it yet. ClearFailing ends the run of failures.
// FailAccounts keeps each account that cannot be read with its own start, forgets those that read
// again, and returns those whose hour has run out and were not named yet; DeferTags makes
// the day's tag pass due again at retryAt.
type Ledger interface {
	Seen(ctx context.Context, identityID string, keys []Key) (map[Key]bool, error)
	Record(ctx context.Context, identityID string, rows []Row) (map[Key]int64, error)
	Prune(ctx context.Context, identityID string, before time.Time) error
	Known(ctx context.Context, identityID string) (map[string]bool, error)
	Learn(ctx context.Context, identityID string, accounts []string) error
	Pool(ctx context.Context, identityID string, since time.Time) ([]Marked, error)
	TakeModelCall(ctx context.Context, identityID string, day time.Time) (bool, error)
	MarkTagged(ctx context.Context, identityID string, keys []Key) error
	DropUnjudged(ctx context.Context, identityID string, before time.Time) (int, error)
	Fail(ctx context.Context, identityID string, now time.Time, after time.Duration) (since time.Time, alarm bool, err error)
	ClearFailing(ctx context.Context, identityID string) error
	FailAccounts(ctx context.Context, identityID string, now time.Time, after time.Duration, failing []string) ([]AccountAlarm, error)
	DeferTags(ctx context.Context, identityID string, retryAt time.Time) error
	Scored(ctx context.Context, identityID string, since time.Time) ([]Scored, error)
}
