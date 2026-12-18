package mailalert

import (
	"context"
	"time"
)

// Verdict is what a tick decided about one mail.
type Verdict string

// The verdicts a ledger row holds (migration 0175's CHECK). Seen is a mail that was in the inbox
// when the alerts were switched on; Unjudged one whose context or text could not be read, asked
// again by the next tick.
const (
	VerdictSeen        Verdict = "seen"
	VerdictSkippedList Verdict = "skipped_list"
	VerdictQuiet       Verdict = "quiet"
	VerdictAlerted     Verdict = "alerted"
	VerdictUnjudged    Verdict = "unjudged"
	VerdictDropped     Verdict = "dropped"
	VerdictBaselineCap Verdict = "baseline_cap"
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
// Record writes rows, never rewriting a settled one; Prune drops rows of mail received before
// before. Known is the accounts whose inbox the alerts already settled once, and Learn adds to
// them: an account they do not know has a backlog, not news.
type Ledger interface {
	Seen(ctx context.Context, identityID string, keys []Key) (map[Key]bool, error)
	Record(ctx context.Context, identityID string, rows []Row) error
	Prune(ctx context.Context, identityID string, before time.Time) error
	Known(ctx context.Context, identityID string) (map[string]bool, error)
	Learn(ctx context.Context, identityID string, accounts []string) error
	Pool(ctx context.Context, identityID string, since time.Time) ([]Marked, error)
	ModelCallsSince(ctx context.Context, identityID string, since time.Time) (int, error)
	MarkTagged(ctx context.Context, identityID string, keys []Key) error
	DropUnjudged(ctx context.Context, identityID string, before time.Time) (int, error)
}
