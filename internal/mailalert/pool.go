package mailalert

import (
	"context"
	"log/slog"
	"time"

	"github.com/chetto1983/aura/internal/gofermail"
)

const (
	// alertTag is the Gofer tag a person marks the mail they wanted an alert for (plan 1's ground
	// truth).
	alertTag = "avviso"
	// tagPassEvery is how often a tick reads the tags: a tick never re-reads two months of mail.
	tagPassEvery = 24 * time.Hour
)

// The tag pass's line in a tick's summary.
const (
	tagsRead    = "read"
	tagsPartial = "partial"
	tagsFailed  = "failed"
)

// poolEntry is a ledger row as an example, when its text was read and it carries a mark. A mail the
// route refused is never one: its text, shown in another mail's question, could be refused again.
func poolEntry(r Row, tagged bool, feedback string) (Marked, bool) {
	if r.Text == (Text{}) || r.Verdict == VerdictBaselineRejected || r.Verdict == VerdictBaselineRejectedAlerted {
		return Marked{}, false
	}
	it := Marked{Mail: Mail{Account: r.Account, ID: r.MessageID, From: gofermail.BareAddress(r.Text.From), Received: r.Received}, Text: r.Text}
	yes, marked := rowMark(r.Verdict, tagged, feedback)
	if !marked {
		return Marked{}, false
	}
	it.Yes = yes
	return it, true
}

// rowMark is the one mark a ledger row carries, for the example pool and the retune alike: the
// person's answer on its alert, else the avviso tag, else "no" for a mail that was not alerted, by
// the model or by the baseline past the day's cap. An alerted mail with neither has no mark.
func rowMark(verdict Verdict, tagged bool, feedback string) (yes, marked bool) {
	switch {
	case feedback == FeedbackUseful:
		return true, true
	case feedback == FeedbackNotUseful:
		return false, true
	case tagged:
		return true, true
	default:
		return false, verdict == VerdictQuiet || verdict == VerdictBaselineCap
	}
}

// examplesFor is what the model is shown about m: Examples from the pool, as data.
func examplesFor(pool []Marked, m Mail) []Example {
	picked := Examples(pool, m, exampleCount)
	ex := make([]Example, len(picked))
	for i, e := range picked {
		ex[i] = Example{Text: e.Text, Yes: e.Yes}
	}
	return ex
}

// tagPass reads the avviso tags of the last 60 days at most once a day, and returns its summary
// line, "" when it was not due. It never fails the tick, and it has tagPassBudget of the run: a pass
// that fails is not stamped as read, but it is due again only after tagRetryAfter, and the alerts go
// on with the pool they have.
func (w *Watch) tagPass(ctx context.Context, identityID string, s Settings, now time.Time) string {
	if now.Sub(s.TagsReadAt) < tagPassEvery {
		return ""
	}
	pass, cancel := context.WithTimeout(ctx, tagPassBudget)
	defer cancel()
	unread, err := w.readTags(pass, identityID, now)
	switch {
	case err != nil:
		if err := w.Ledger.DeferTags(ctx, identityID, now.Add(tagRetryAfter)); err != nil {
			slog.Warn("mail alerts: the tag pass could not be deferred", "error", err)
		}
		return tagsFailed
	case unread > 0:
		return tagsPartial
	}
	return tagsRead
}

// readTags writes the tagged mail older than the tick's two days that the ledger has not settled,
// as seen with its text, then sets the tags whole, so a mail untagged since loses its mark. Younger
// mail is the tick's to judge: a Gofer rule can tag a mail on arrival, and settling it here would
// swallow its alert; a later pass marks it. A tagged mail whose text cannot be read is left out
// until the next pass, and counted.
func (w *Watch) readTags(ctx context.Context, identityID string, now time.Time) (int, error) {
	tagged, err := Tagged(ctx, w.Mail, alertTag, now.Add(-ledgerKeep), now)
	if err != nil {
		return 0, err
	}
	keys := make([]Key, 0, len(tagged))
	for _, m := range tagged {
		keys = append(keys, m.ledgerKey())
	}
	settledKeys, err := w.Ledger.Seen(ctx, identityID, keys)
	if err != nil {
		return 0, err
	}
	var rows []Row
	unread := 0
	for _, m := range tagged {
		if settledKeys[m.ledgerKey()] || !m.Received.Before(now.Add(-inboxLookback)) {
			continue
		}
		text, err := ReadText(ctx, w.Mail, m)
		if err != nil {
			unread++
			continue
		}
		rows = append(rows, Row{Key: m.ledgerKey(), Received: m.Received, Verdict: VerdictSeen, Text: text})
	}
	// A pass that ran out of its budget still writes what it read, on a short context past it.
	write, cancel := settleContext(ctx)
	defer cancel()
	if _, err := w.Ledger.Record(write, identityID, rows, nil); err != nil {
		return 0, err
	}
	return unread, w.Ledger.MarkTagged(write, identityID, keys)
}
