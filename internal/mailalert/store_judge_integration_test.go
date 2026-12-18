//go:build db_integration

// The live-Postgres tier of what the decision model reads: the person's sentence, the example
// pool and its marks, the day's call count, and the drop of mail no tick could judge.
//
//	go test -tags db_integration -run 'TestMailAlertSentence|TestTheLedgerPools|TestTheLedgerCounts' ./internal/mailalert/
package mailalert

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/db"
)

// Go → text → Go: 300 accented letters and 300 emoji are 300 characters for Postgres as for Go.
func TestMailAlertSentenceRoundTrips(t *testing.T) {
	pool := migratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := seedIdentity(t, pool)
	accented := string([]rune(strings.Repeat("Perché è già così? Clienti più urgenti, città. ", 10))[:SentenceRunes])
	for _, sentence := range []string{accented, strings.Repeat("📬", SentenceRunes), "mail di Monica, clienti con problemi urgenti", ""} {
		if utf8.RuneCountInString(sentence) > SentenceRunes || (sentence != "" && strings.TrimSpace(sentence) != sentence) {
			t.Fatalf("fixture of %d runes", utf8.RuneCountInString(sentence))
		}
		if err := store.SetSentence(ctx, owner, sentence); err != nil {
			t.Fatalf("set %d runes: %v", utf8.RuneCountInString(sentence), err)
		}
		got, err := store.Get(ctx, owner)
		if err != nil || got.Sentence != sentence || got.Threshold != DefaultThreshold || got.Memory || got.Documents {
			t.Fatalf("read back %+v, %v", got, err)
		}
	}
	if err := store.SetSentence(ctx, owner, strings.Repeat("è", SentenceRunes+1)); err == nil {
		t.Fatal("301 characters were kept")
	}
	if got, err := store.Get(ctx, owner); err != nil || got.Sentence != "" {
		t.Fatalf("a refused sentence changed the kept one: %+v, %v", got, err)
	}
	other := seedIdentity(t, pool)
	if err := store.SetSentence(ctx, other, "solo mia"); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, owner); err != nil || got.Sentence != "" {
		t.Fatalf("another identity's sentence reached this one: %+v, %v", got, err)
	}
}

// The pool reads back every mark as pool_test.go's fake does, and MarkTagged sets the day's tags
// whole: a mail untagged since the last pass loses its mark.
func TestTheLedgerPoolsWhatThePersonMarked(t *testing.T) {
	pool := migratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := seedIdentity(t, pool)
	now := time.Now().UTC().Truncate(time.Second)
	text := Text{From: "Rossi, Ada <ada@x.it>", Subject: "Perché", Lead: "riga"}
	p := 0.7
	rows := []Row{
		{Account: "w", MessageID: "useful", Received: now.Add(-time.Hour), Verdict: VerdictAlerted, Probability: &p, Text: text},
		{Account: "w", MessageID: "tagged", Received: now.Add(-2 * time.Hour), Verdict: VerdictQuiet, Text: text},
		{Account: "w", MessageID: "quiet", Received: now.Add(-3 * time.Hour), Verdict: VerdictQuiet, Text: text},
		{Account: "w", MessageID: "alerted", Received: now.Add(-4 * time.Hour), Verdict: VerdictAlerted, Text: text},
		{Account: "w", MessageID: "seen", Received: now.Add(-5 * time.Hour), Verdict: VerdictSeen},
		{Account: "w", MessageID: "old", Received: now.Add(-10 * 24 * time.Hour), Verdict: VerdictQuiet, Text: text},
	}
	if err := store.Record(ctx, owner, rows); err != nil {
		t.Fatal(err)
	}
	if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE aura.mail_alert_ledger SET feedback = 'useful' WHERE message_id = 'useful'`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkTagged(ctx, owner, []Key{{Account: "w", MessageID: "quiet"}, {Account: "w", MessageID: "seen"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkTagged(ctx, owner, []Key{{Account: "w", MessageID: "tagged"}, {Account: "w", MessageID: "seen"}, {Account: "other", MessageID: "tagged"}}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Pool(ctx, owner, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	marks := map[string]bool{}
	for _, it := range got {
		marks[it.Mail.ID] = it.Yes
		if it.Mail.From != "ada@x.it" || it.Text != text || it.Mail.Account != "w" {
			t.Fatalf("pool mail %+v", it)
		}
	}
	if len(marks) != 3 || !marks["useful"] || !marks["tagged"] || marks["quiet"] {
		t.Fatalf("marks %v", marks)
	}
	settings, err := store.Get(ctx, owner)
	if err != nil || time.Since(settings.TagsReadAt) > time.Minute {
		t.Fatalf("the tag pass is stamped: %+v, %v", settings, err)
	}
	if other, err := store.Pool(ctx, seedIdentity(t, pool), time.Time{}); err != nil || len(other) != 0 {
		t.Fatalf("another identity pools %v, %v", other, err)
	}
}

// The cap counts the rows a model answered since a time; the drop settles unjudged mail older than
// the window and leaves the younger to the next tick.
func TestTheLedgerCountsCallsAndDropsWhatItCouldNotJudge(t *testing.T) {
	pool := migratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := seedIdentity(t, pool)
	now := time.Now().UTC()
	p := 0.4
	rows := []Row{
		{Account: "w", MessageID: "asked1", Received: now, Verdict: VerdictQuiet, Probability: &p},
		{Account: "w", MessageID: "asked2", Received: now, Verdict: VerdictAlerted, Probability: &p},
		{Account: "w", MessageID: "capped", Received: now, Verdict: VerdictBaselineCap},
		{Account: "w", MessageID: "old", Received: now.Add(-49 * time.Hour), Verdict: VerdictUnjudged},
		{Account: "w", MessageID: "young", Received: now.Add(-47 * time.Hour), Verdict: VerdictUnjudged},
	}
	if err := store.Record(ctx, owner, rows); err != nil {
		t.Fatal(err)
	}
	if n, err := store.ModelCallsSince(ctx, owner, now.Add(-time.Hour)); err != nil || n != 2 {
		t.Fatalf("calls %d, %v", n, err)
	}
	if n, err := store.ModelCallsSince(ctx, owner, now.Add(time.Hour)); err != nil || n != 0 {
		t.Fatalf("calls after the hour %d, %v", n, err)
	}
	if n, err := store.DropUnjudged(ctx, owner, now.Add(-48*time.Hour)); err != nil || n != 1 {
		t.Fatalf("dropped %d, %v", n, err)
	}
	if got, _ := readRow(t, pool, owner, Key{Account: "w", MessageID: "old"}); got.verdict != "dropped" {
		t.Fatalf("old row %+v", got)
	}
	if got, _ := readRow(t, pool, owner, Key{Account: "w", MessageID: "young"}); got.verdict != "unjudged" {
		t.Fatalf("young row %+v", got)
	}
	if n, err := store.ModelCallsSince(ctx, seedIdentity(t, pool), time.Time{}); err != nil || n != 0 {
		t.Fatalf("another identity counts %d, %v", n, err)
	}
}

// A tick on the Postgres ledger: a model that fails leaves the mail unjudged in the table, the tag
// pass writes the tagged mail it never saw and stamps itself, and the next tick asks again with the
// person's sentence and that mail as its example, then counts its calls from the table.
func TestTheTickJudgesOnWhatTheLedgerKeeps(t *testing.T) {
	pool := migratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := seedIdentity(t, pool)
	now := time.Now().UTC().Truncate(time.Second)
	g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)), row("2", "a1", "ivo@y.it", now.Add(-2*time.Minute)))
	g.all = []map[string]any{row("t", "a1", "eve@y.it", now.Add(-10*24*time.Hour), "avviso")}
	g.read["t"] = map[string]any{"id": "t", "from": map[string]any{"name": "Eve", "email": "eve@y.it"}, "subject": "Rinnovo", "body": "scade"}
	if err := store.Learn(ctx, owner, []string{"a1", "a2"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetSentence(ctx, owner, "clienti con problemi urgenti"); err != nil {
		t.Fatal(err)
	}
	w := &Watch{Mail: g, CRM: &fakeCRM{}, Ledger: store, Settings: store, Now: func() time.Time { return now }}
	w.Decide = (&tickDecider{err: errors.New("route down")}).decide
	if out, err := w.Tick(ctx, owner); err != nil || out.Notice != "" || !strings.Contains(out.Summary, "unjudged=2 ") || !strings.Contains(out.Summary, "tags=read ") {
		t.Fatalf("first tick: %+v, %v", out, err)
	}
	if got, ok := readRow(t, pool, owner, Key{Account: "a1", MessageID: "1"}); !ok || got.verdict != "unjudged" || got.probability != nil || *got.subject != "Offerta 1" {
		t.Fatalf("an unjudged mail is a row with its text: %+v", got)
	}
	if got, ok := readRow(t, pool, owner, Key{Account: "a1", MessageID: "t"}); !ok || got.verdict != "seen" || *got.subject != "Rinnovo" {
		t.Fatalf("the tagged mail: %+v", got)
	}

	d := &tickDecider{p: map[string]float64{"1": 0.9, "2": 0.2}}
	w.Decide = d.decide
	out, err := w.Tick(ctx, owner)
	if err != nil || !strings.Contains(out.Notice, "Offerta 1") || strings.Contains(out.Summary, "tags=") || len(d.states) != 2 {
		t.Fatalf("second tick: %+v, calls %d, %v", out, len(d.states), err)
	}
	if !strings.Contains(d.instructions[0], "clienti con problemi urgenti") ||
		!strings.Contains(d.states[0], "Example 1, the person wanted an alert: yes\nFrom: Eve <eve@y.it>\nSubject: Rinnovo\n") {
		t.Fatalf("asked without the sentence or the tagged example: %q / %q", d.instructions[0], d.states[0])
	}
	alerted, _ := readRow(t, pool, owner, Key{Account: "a1", MessageID: "1"})
	if alerted.verdict != "alerted" || *alerted.probability != 0.9 || *alerted.threshold != DefaultThreshold || alerted.reason != reasonSentence {
		t.Fatalf("alerted row %+v", alerted)
	}
	if n, err := store.ModelCallsSince(ctx, owner, now.Add(-time.Hour)); err != nil || n != 2 {
		t.Fatalf("calls %d, %v", n, err)
	}
}
