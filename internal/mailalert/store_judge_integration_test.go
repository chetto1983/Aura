//go:build db_integration

// The live-Postgres tier of what the decision model reads: the person's sentence, the example
// pool and its marks, the day's call counter, and the drop of mail no tick could judge.
//
//	go test -tags db_integration -run 'TestMailAlertSentence|TestMailAlertArms|TestTheLedgerPools|TestTheLedger|TestTwoTicks|TestTheTick' ./internal/mailalert/
package mailalert

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
)

// Go → text → Go: 300 accented letters and 300 emoji are 300 characters for Postgres as for Go.
func TestMailAlertSentenceRoundTrips(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	accented := string([]rune(strings.Repeat("Perché è già così? Clienti più urgenti, città. ", 10))[:SentenceRunes])
	for _, sentence := range []string{accented, strings.Repeat("📬", SentenceRunes), "mail di Monica, clienti con problemi urgenti", ""} {
		if utf8.RuneCountInString(sentence) > SentenceRunes || (sentence != "" && strings.TrimSpace(sentence) != sentence) {
			t.Fatalf("fixture of %d runes", utf8.RuneCountInString(sentence))
		}
		if err := store.Apply(ctx, owner, Change{Sentence: ptr(sentence)}); err != nil {
			t.Fatalf("set %d runes: %v", utf8.RuneCountInString(sentence), err)
		}
		got, err := store.Get(ctx, owner)
		if err != nil || got.Sentence != sentence || got.Threshold != DefaultThreshold || got.Memory || got.Documents {
			t.Fatalf("read back %+v, %v", got, err)
		}
	}
	if err := store.Apply(ctx, owner, Change{Sentence: ptr(strings.Repeat("è", SentenceRunes+1))}); err == nil {
		t.Fatal("301 characters were kept")
	}
	if got, err := store.Get(ctx, owner); err != nil || got.Sentence != "" {
		t.Fatalf("a refused sentence changed the kept one: %+v, %v", got, err)
	}
	other := pgtest.SeedIdentity(t, pool, "mailalert")
	if err := store.Apply(ctx, other, Change{Sentence: ptr("solo mia")}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, owner); err != nil || got.Sentence != "" {
		t.Fatalf("another identity's sentence reached this one: %+v, %v", got, err)
	}
}

// The pool reads back every mark as pool_test.go's fake does, and MarkTagged sets the day's tags
// whole: a mail untagged since the last pass loses its mark.
func TestTheLedgerPoolsWhatThePersonMarked(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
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
	if _, err := store.Record(ctx, owner, rows, nil); err != nil {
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
	if other, err := store.Pool(ctx, pgtest.SeedIdentity(t, pool, "mailalert"), time.Time{}); err != nil || len(other) != 0 {
		t.Fatalf("another identity pools %v, %v", other, err)
	}
}

// takesLeft takes the day's calls until the counter refuses one, and says how many it took.
func takesLeft(t *testing.T, store *Store, identityID string, day time.Time) int {
	t.Helper()
	for n := 0; n <= dailyModelCalls; n++ {
		ok, err := store.TakeModelCall(context.Background(), identityID, day)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			return n
		}
	}
	t.Fatalf("the counter took more than %d calls on %v", dailyModelCalls, day)
	return 0
}

// The counter starts each local day from none, counts a late tick's call on the newer day rather
// than going back, and is one per identity.
func TestTheLedgerCountsEveryCallOfTheDay(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	day := time.Date(2026, 12, 15, 23, 0, 0, 0, time.UTC)
	if n := takesLeft(t, store, owner, day); n != dailyModelCalls {
		t.Fatalf("a fresh day took %d calls", n)
	}
	next := day.Add(24 * time.Hour)
	for _, d := range []time.Time{next, day} {
		if ok, err := store.TakeModelCall(ctx, owner, d); err != nil || !ok {
			t.Fatalf("take on %v: %v, %v", d, ok, err)
		}
	}
	if n := takesLeft(t, store, owner, next); n != dailyModelCalls-2 {
		t.Fatalf("the next day took %d more, want %d: a late call goes on the newer day", n, dailyModelCalls-2)
	}
	if n := takesLeft(t, store, pgtest.SeedIdentity(t, pool, "mailalert"), next); n != dailyModelCalls {
		t.Fatalf("another identity took %d calls", n)
	}
	if got, err := store.Get(ctx, owner); err != nil || got != defaultSettings {
		t.Fatalf("the counter changed the person's settings: %+v, %v", got, err)
	}
}

// I1 on Postgres: two ticks racing on one identity never start more than the day's calls between
// them, because each call is taken with one atomic upsert.
func TestTwoTicksRacingNeverPassTheCap(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	day := time.Date(2026, 12, 15, 23, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	var wg sync.WaitGroup
	taken, failed := 0, 0
	for range 2 {
		wg.Go(func() {
			for range dailyModelCalls * 3 / 4 {
				ok, err := store.TakeModelCall(context.Background(), owner, day)
				mu.Lock()
				switch {
				case err != nil:
					failed++
				case ok:
					taken++
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if failed != 0 || taken != dailyModelCalls {
		t.Fatalf("taken %d, failed %d, want %d taken", taken, failed, dailyModelCalls)
	}
}

// T2: a zone moved mid-day keeps the day the counter started in. Moved west, the person's new
// midnight comes six hours after the counted one and starts no second day; the day after it does.
// A 23-hour day, the one a clock change makes, is still a day of its own.
func TestAZoneChangeKeepsTheDayItStartedIn(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	rome := time.Date(2026, 12, 15, 23, 0, 0, 0, time.UTC) // 16 December begins in Rome
	if n := takesLeft(t, store, owner, rome); n != dailyModelCalls {
		t.Fatalf("a fresh day took %d calls", n)
	}
	newYork := rome.Add(6 * time.Hour) // 16 December begins in New York
	if n := takesLeft(t, store, owner, newYork); n != 0 {
		t.Fatalf("moving west six hours in started a second day of %d calls", n)
	}
	if n := takesLeft(t, store, owner, newYork.Add(24*time.Hour)); n != dailyModelCalls {
		t.Fatalf("the next New York day took %d calls", n)
	}

	dst := pgtest.SeedIdentity(t, pool, "mailalert")
	spring := time.Date(2027, 3, 27, 23, 0, 0, 0, time.UTC) // 28 March begins in Rome, a 23-hour day
	if n := takesLeft(t, store, dst, spring); n != dailyModelCalls {
		t.Fatalf("the short day took %d calls", n)
	}
	if n := takesLeft(t, store, dst, spring.Add(23*time.Hour)); n != dailyModelCalls {
		t.Fatalf("the day after a 23-hour day took %d calls", n)
	}
}

// The drop settles unjudged mail older than the window and leaves the younger to the next tick.
func TestTheLedgerDropsWhatItCouldNotJudge(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	now := time.Now().UTC()
	rows := []Row{
		{Account: "w", MessageID: "old", Received: now.Add(-49 * time.Hour), Verdict: VerdictUnjudged},
		{Account: "w", MessageID: "young", Received: now.Add(-47 * time.Hour), Verdict: VerdictUnjudged},
	}
	if _, err := store.Record(ctx, owner, rows, nil); err != nil {
		t.Fatal(err)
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
}

// A tick on the Postgres ledger: a model that fails leaves the mail unjudged in the table, the tag
// pass writes the tagged mail it never saw and stamps itself, and the next tick asks again with the
// person's sentence and that mail as its example. Every call of both ticks is on the day's counter.
func TestTheTickJudgesOnWhatTheLedgerKeeps(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	now := time.Now().UTC().Truncate(time.Second)
	g := tickWorld(now, row("1", "a1", "eve@y.it", now.Add(-time.Minute)), row("2", "a1", "ivo@y.it", now.Add(-2*time.Minute)))
	g.all = []map[string]any{row("t", "a1", "eve@y.it", now.Add(-10*24*time.Hour), "avviso")}
	g.read["t"] = map[string]any{"id": "t", "from": map[string]any{"name": "Eve", "email": "eve@y.it"}, "subject": "Rinnovo", "body": "scade"}
	if _, err := store.Record(ctx, owner, nil, []string{"a1", "a2"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Apply(ctx, owner, Change{Sentence: ptr("clienti con problemi urgenti")}); err != nil {
		t.Fatal(err)
	}
	w := &Watch{Mail: g, CRM: &fakeCRM{}, Ledger: store, Settings: store, Now: func() time.Time { return now }}
	w.Decide = (&tickDecider{err: errors.New("route down")}).decide
	if out, err := w.Tick(ctx, owner); !errors.Is(err, ErrUnreachable) || out.Notice != "" || !strings.Contains(out.Summary, "unjudged=2 ") || !strings.Contains(out.Summary, "tags=read ") {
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
	// The route's failure stopped the first tick at its first call (Ruling 13): one failed, two answered.
	if n := takesLeft(t, store, owner, startOfDay(now, time.UTC)); n != dailyModelCalls-3 {
		t.Fatalf("the day has %d calls left after three, the failed one included", n)
	}
}

func ptr[T any](v T) *T { return &v }

// Go → columns → Go: the two arms start off, each is kept on its own, and a change
// refused whole keeps none of it.
func TestMailAlertArmsRoundTripInPostgres(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	if got, err := store.Get(ctx, owner); err != nil || got.Memory || got.Documents {
		t.Fatalf("a new identity: %+v, %v", got, err)
	}
	if err := store.Apply(ctx, owner, Change{Memory: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, owner); err != nil || !got.Memory || got.Documents {
		t.Fatalf("memory on: %+v, %v", got, err)
	}
	if err := store.Apply(ctx, owner, Change{Documents: ptr(true), Memory: ptr(false), Sentence: ptr("clienti")}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, owner); err != nil || got.Memory || !got.Documents || got.Sentence != "clienti" {
		t.Fatalf("three at once: %+v, %v", got, err)
	}
	if err := store.Apply(ctx, owner, Change{Memory: ptr(true), Sentence: ptr(strings.Repeat("è", SentenceRunes+1))}); err == nil {
		t.Fatal("301 characters were kept")
	}
	if got, err := store.Get(ctx, owner); err != nil || got.Memory || got.Sentence != "clienti" {
		t.Fatalf("a refused change kept part of itself: %+v, %v", got, err)
	}
}
