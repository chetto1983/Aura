//go:build db_integration

package mailalert

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
)

func readFeedback(t *testing.T, pool *pgxpool.Pool, identityID string, k Key) *string {
	t.Helper()
	var feedback *string
	err := db.WithIdentityTxRaw(context.Background(), pool, identityID, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT feedback FROM aura.mail_alert_ledger WHERE account = $1 AND message_id = $2`,
			k.Account, k.MessageID).Scan(&feedback)
	})
	if err != nil {
		t.Fatalf("read feedback of %v: %v", k, err)
	}
	return feedback
}

// Review Focus 2 at the database: the last press wins, a ref of another person's alert, of a mail
// that was not alerted or of no row at all changes nothing, and the write is the app role's, under
// RLS.
func TestTheLedgerKeepsThePersonsAnswer(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner, other := pgtest.SeedIdentity(t, pool, "mailalert"), pgtest.SeedIdentity(t, pool, "mailalert")
	now := time.Now().UTC()
	alerted := Row{Account: "work", MessageID: "m1", Received: now, Verdict: VerdictAlerted}
	capped := Row{Account: "work", MessageID: "m2", Received: now, Verdict: VerdictBaselineCapAlerted}
	quiet := Row{Account: "work", MessageID: "m3", Received: now, Verdict: VerdictQuiet}
	refused := Row{Account: "work", MessageID: "m4", Received: now, Verdict: VerdictBaselineRejectedAlerted}
	refs, err := store.Record(ctx, owner, []Row{alerted, capped, quiet, refused}, nil)
	if err != nil || len(refs) != 4 || refs[alerted.Key] == 0 || refs[alerted.Key] == refs[capped.Key] {
		t.Fatalf("refs %v, %v", refs, err)
	}
	if again, err := store.Record(ctx, owner, []Row{{Key: alerted.Key, Received: now, Verdict: VerdictSeen}}, nil); err != nil || len(again) != 0 {
		t.Fatalf("a settled row is not written again, so it has no ref: %v, %v", again, err)
	}

	if err := store.Answer(ctx, owner, refs[alerted.Key], false); err != nil {
		t.Fatalf("answer: %v", err)
	}
	if got := readFeedback(t, pool, owner, alerted.Key); got == nil || *got != FeedbackNotUseful {
		t.Fatalf("feedback %v, want not_useful", got)
	}
	if err := store.Answer(ctx, owner, refs[alerted.Key], true); err != nil {
		t.Fatalf("second answer: %v", err)
	}
	if err := store.Answer(ctx, owner, refs[capped.Key], true); err != nil {
		t.Fatalf("answer on the baseline's alert past the cap: %v", err)
	}
	if err := store.Answer(ctx, owner, refs[refused.Key], true); err != nil {
		t.Fatalf("answer on the baseline's alert of a refused mail: %v", err)
	}
	if got := readFeedback(t, pool, owner, refused.Key); got == nil || *got != FeedbackUseful {
		t.Fatalf("feedback on the refused mail's alert %v", got)
	}
	if seen, err := store.Seen(ctx, owner, []Key{refused.Key}); err != nil || !seen[refused.Key] {
		t.Fatalf("a refused mail is settled, never asked again: %v, %v", seen, err)
	}
	for name, c := range map[string]struct {
		identity string
		ref      int64
	}{
		"another person's alert": {other, refs[alerted.Key]},
		"a mail not alerted":     {owner, refs[quiet.Key]},
		"no row":                 {owner, refs[quiet.Key] + 1_000_000},
	} {
		if err := store.Answer(ctx, c.identity, c.ref, false); !errors.Is(err, ErrUnknownAlert) {
			t.Fatalf("%s: err %v, want ErrUnknownAlert", name, err)
		}
	}
	if got := readFeedback(t, pool, owner, alerted.Key); got == nil || *got != FeedbackUseful {
		t.Fatalf("the last press wins and nothing else touched it: %v", got)
	}
	if got := readFeedback(t, pool, owner, quiet.Key); got != nil {
		t.Fatalf("a mail not alerted takes no answer: %v", *got)
	}
}

// The scored points are the mail with a probability and the pool's mark: the answer before the tag,
// and "no" for a quiet mail nobody marked; the threshold they tune is kept; a capped mail the
// baseline did not alert is an example of "no".
func TestTheLedgerScoresWhatThePersonMarked(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	now := time.Now().UTC()
	p := func(v float64) *float64 { return &v }
	text := Text{From: "Ada <ada@x.it>", Subject: "s", Lead: "l"}
	rows := []Row{
		{Account: "a", MessageID: "useful", Received: now, Verdict: VerdictAlerted, Probability: p(0.8), Threshold: p(0.5), Text: text},
		{Account: "a", MessageID: "notuseful", Received: now, Verdict: VerdictAlerted, Probability: p(0.7), Threshold: p(0.5), Text: text},
		{Account: "a", MessageID: "tagged", Received: now, Verdict: VerdictQuiet, Probability: p(0.3), Threshold: p(0.5), Text: text},
		{Account: "a", MessageID: "unmarked", Received: now, Verdict: VerdictQuiet, Probability: p(0.2), Threshold: p(0.5), Text: text},
		{Account: "a", MessageID: "noprob", Received: now, Verdict: VerdictSeen, Text: text},
		{Account: "a", MessageID: "old", Received: now.Add(-90 * 24 * time.Hour), Verdict: VerdictAlerted, Probability: p(0.9), Text: text},
		{Account: "a", MessageID: "capped", Received: now, Verdict: VerdictBaselineCap, Text: text},
	}
	refs, err := store.Record(ctx, owner, rows, nil)
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	for id, useful := range map[string]bool{"useful": true, "notuseful": false, "old": true} {
		if err := store.Answer(ctx, owner, refs[Key{Account: "a", MessageID: id}], useful); err != nil {
			t.Fatalf("answer %s: %v", id, err)
		}
	}
	if err := store.MarkTagged(ctx, owner, []Key{{Account: "a", MessageID: "tagged"}, {Account: "a", MessageID: "notuseful"}, {Account: "a", MessageID: "noprob"}}); err != nil {
		t.Fatalf("tag: %v", err)
	}
	points, err := store.Scored(ctx, owner, now.Add(-ledgerKeep))
	if err != nil {
		t.Fatalf("scored: %v", err)
	}
	got := map[float64]bool{}
	for _, s := range points {
		got[s.Probability] = s.Yes
	}
	if _, unmarked := got[0.2]; len(points) != 4 || !got[0.8] || got[0.7] || !got[0.3] || !unmarked || got[0.2] {
		t.Fatalf("points %+v, want 0.8 yes, 0.7 no (the answer beats the tag), 0.3 yes, 0.2 no (quiet)", points)
	}
	marked, err := store.Pool(ctx, owner, now.Add(-ledgerKeep))
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	inPool := false
	for _, it := range marked {
		if it.Mail.ID == "capped" {
			inPool = !it.Yes
		}
	}
	if !inPool {
		t.Fatal("a capped mail the baseline did not alert is an example of no")
	}

	if err := store.SetThreshold(ctx, owner, 0.65); err != nil {
		t.Fatalf("set threshold: %v", err)
	}
	if s, err := store.Get(ctx, owner); err != nil || s.Threshold != 0.65 {
		t.Fatalf("threshold %v, %v", s.Threshold, err)
	}
	if err := store.SetThreshold(ctx, owner, 1.5); err == nil {
		t.Fatal("a threshold past 1 is refused by the CHECK")
	}
}
