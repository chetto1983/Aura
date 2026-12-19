//go:build db_integration

// The live-Postgres tier of the ledger: what a tick writes must read back as it was written, and
// one person's mail must stay out of another's reach.
//
//	go test -tags db_integration -run TestTheLedger ./internal/mailalert/
package mailalert

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
)

// storedRow is a ledger row as Postgres holds it.
type storedRow struct {
	received               time.Time
	verdict, reason        string
	probability, threshold *float64
	from, subject, lead    *string
}

func readRow(t *testing.T, pool *pgxpool.Pool, identityID string, k Key) (storedRow, bool) {
	t.Helper()
	var got storedRow
	err := db.WithIdentityTxRaw(context.Background(), pool, identityID, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT received_at, verdict, reason, probability, threshold,
			from_address, subject, lead FROM aura.mail_alert_ledger WHERE account = $1 AND message_id = $2`,
			k.Account, k.MessageID).Scan(&got.received, &got.verdict, &got.reason, &got.probability,
			&got.threshold, &got.from, &got.subject, &got.lead)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return storedRow{}, false
	}
	if err != nil {
		t.Fatalf("read %v: %v", k, err)
	}
	return got, true
}

func TestTheLedgerReadsBackWhatATickWrote(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	received := time.Date(2026, 12, 18, 9, 30, 15, 123456789, time.UTC)
	probability, threshold := 0.73, 0.5
	lead := strings.Repeat("è", leadRunes)
	alerted := Row{
		Account: "work", MessageID: "m1", Received: received, Verdict: VerdictAlerted,
		Probability: &probability, Threshold: &threshold, Reason: "le hai già scritto",
		Text: Text{From: "Zoë <zoe@example.it>", Subject: "<b>*Perché*</b> [a](b)", Lead: lead},
	}
	seen := Row{Account: "work", MessageID: "m2", Received: received, Verdict: VerdictSeen}
	if _, err := store.Record(ctx, owner, []Row{alerted, seen}, nil); err != nil {
		t.Fatalf("record: %v", err)
	}

	got, ok := readRow(t, pool, owner, alerted.Key)
	if !ok || got.verdict != "alerted" || got.reason != alerted.Reason || !got.received.Equal(received.Truncate(time.Microsecond)) {
		t.Fatalf("alerted row = %+v", got)
	}
	if *got.probability != probability || *got.threshold != threshold {
		t.Fatalf("probability %v, threshold %v", *got.probability, *got.threshold)
	}
	if *got.from != alerted.Text.From || *got.subject != alerted.Text.Subject || *got.lead != lead {
		t.Fatalf("text = %q, %q, %d runes", *got.from, *got.subject, len([]rune(*got.lead)))
	}
	got, ok = readRow(t, pool, owner, seen.Key)
	if !ok || got.verdict != "seen" || got.probability != nil || got.threshold != nil || got.from != nil || got.subject != nil || got.lead != nil {
		t.Fatalf("a seen mail keeps no score and no text: %+v", got)
	}

	keys := []Key{alerted.Key, seen.Key, {Account: "home", MessageID: "m1"}}
	settled, err := store.Seen(ctx, owner, keys)
	if err != nil || len(settled) != 2 || !settled[alerted.Key] || !settled[seen.Key] {
		t.Fatalf("settled = %v, %v", settled, err)
	}
	if other, err := store.Seen(ctx, pgtest.SeedIdentity(t, pool, "mailalert"), keys); err != nil || len(other) != 0 {
		t.Fatalf("another identity sees %v, %v", other, err)
	}
}

// Switching on twice marks the inbox seen twice: an alerted mail stays alerted and is not doubled.
func TestTheLedgerNeverRewritesASettledVerdict(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	now := time.Now().UTC()
	key := Key{Account: "work", MessageID: "m1"}
	if _, err := store.Record(ctx, owner, []Row{{Key: key, Received: now, Verdict: VerdictAlerted}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Record(ctx, owner, []Row{{Key: key, Received: now, Verdict: VerdictSeen}}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := readRow(t, pool, owner, key); got.verdict != "alerted" {
		t.Fatalf("verdict = %q, want alerted", got.verdict)
	}
	var rows int
	if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM aura.mail_alert_ledger`).Scan(&rows)
	}); err != nil || rows != 1 {
		t.Fatalf("rows = %d, %v", rows, err)
	}

	unjudged := Key{Account: "work", MessageID: "m2"}
	if _, err := store.Record(ctx, owner, []Row{{Key: unjudged, Received: now, Verdict: VerdictUnjudged}}, nil); err != nil {
		t.Fatal(err)
	}
	if settled, err := store.Seen(ctx, owner, []Key{unjudged}); err != nil || settled[unjudged] {
		t.Fatalf("an unjudged mail is not settled: %v, %v", settled, err)
	}
	if _, err := store.Record(ctx, owner, []Row{{Key: unjudged, Received: now, Verdict: VerdictQuiet}}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := readRow(t, pool, owner, unjudged); got.verdict != "quiet" {
		t.Fatalf("an unjudged mail takes its verdict: %q", got.verdict)
	}
}

// A tick's rows land together or not at all: a row the schema refuses keeps the others out, so the
// tick fails and alerts nothing.
func TestTheLedgerWritesATickWholeOrNotAtAll(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	now := time.Now().UTC()
	good := Row{Account: "work", MessageID: "m1", Received: now, Verdict: VerdictQuiet}
	long := Row{Account: "work", MessageID: "m2", Received: now, Verdict: VerdictQuiet,
		Text: Text{Lead: strings.Repeat("à", leadRunes+1)}}
	if _, err := store.Record(ctx, owner, []Row{good, long}, nil); err == nil {
		t.Fatal("a lead past 600 characters was written")
	}
	if _, ok := readRow(t, pool, owner, good.Key); ok {
		t.Fatal("the row before the refused one was kept")
	}
}

// A new account's settled backlog and the account itself land in one write: an account the
// database refuses keeps none of the rows, so no crash between the two loses its next mail.
func TestTheLedgerLearnsAnAccountWithItsRows(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	backlog := Row{Account: "new", MessageID: "m1", Received: time.Now().UTC(), Verdict: VerdictSeen}
	if _, err := store.Record(ctx, owner, []Row{backlog}, []string{"new", "bro\u0000ken"}); err == nil {
		t.Fatal("an account Postgres refuses was learned")
	}
	if _, ok := readRow(t, pool, owner, backlog.Key); ok {
		t.Fatal("the backlog was written without its account")
	}
	if known, err := store.Known(ctx, owner); err != nil || len(known) != 0 {
		t.Fatalf("known = %v, %v", known, err)
	}
	if _, err := store.Record(ctx, owner, []Row{backlog}, []string{"new"}); err != nil {
		t.Fatal(err)
	}
	if known, err := store.Known(ctx, owner); err != nil || !known["new"] {
		t.Fatalf("known = %v, %v", known, err)
	}
	if _, ok := readRow(t, pool, owner, backlog.Key); !ok {
		t.Fatal("the backlog was not written with its account")
	}
}

func TestTheLedgerForgetsMailOlderThanItsWindow(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	now := time.Now().UTC()
	old := Row{Account: "work", MessageID: "old", Received: now.Add(-ledgerKeep - time.Hour), Verdict: VerdictSeen}
	kept := Row{Account: "work", MessageID: "kept", Received: now.Add(-ledgerKeep + time.Hour), Verdict: VerdictSeen}
	if _, err := store.Record(ctx, owner, []Row{old, kept}, nil); err != nil {
		t.Fatal(err)
	}
	if n, err := store.Prune(ctx, owner, now.Add(-ledgerKeep)); err != nil || n != 1 {
		t.Fatalf("pruned %d, %v", n, err)
	}
	if _, ok := readRow(t, pool, owner, old.Key); ok {
		t.Fatal("a row past the window was kept")
	}
	if _, ok := readRow(t, pool, owner, kept.Key); !ok {
		t.Fatal("a row inside the window was pruned")
	}
}

func TestTheAlertSettingsDefaultUntilThePersonChooses(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	defaults := Settings{Threshold: DefaultThreshold}
	if got, err := store.Get(ctx, owner); err != nil || got != defaults {
		t.Fatalf("settings = %+v, %v", got, err)
	}
	if err := db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO aura.mail_alert_settings (identity_id, sentence, memory) VALUES ($1, $2, true)`,
			owner, "i clienti più importanti")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.Get(ctx, owner); err != nil || got.Sentence != "i clienti più importanti" || !got.Memory || got.Documents ||
		got.Threshold != DefaultThreshold || !got.TagsReadAt.IsZero() {
		t.Fatalf("settings = %+v, %v", got, err)
	}
	if got, err := store.Get(ctx, pgtest.SeedIdentity(t, pool, "mailalert")); err != nil || got != defaults {
		t.Fatalf("another identity reads %+v, %v", got, err)
	}
}

// I2: a NUL in a subject reaches the ledger as a row, not as a failed tick.
func TestTheLedgerWritesAMailWhoseSubjectHeldANul(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	g := twoAccounts()
	g.read = map[string]map[string]any{"1": {
		"id": "1", "from": map[string]any{"name": "Bo\u0000b", "email": "bob@x.it"},
		"subject": "Off\u0000erta", "body": "Ciao\u0000 a tutti",
	}}
	text, err := ReadText(ctx, g, Mail{Account: "a1", ID: "1"})
	if err != nil {
		t.Fatal(err)
	}
	row := Row{Account: "a1", MessageID: "1", Received: time.Now().UTC(), Verdict: VerdictQuiet, Text: text}
	if _, err := store.Record(ctx, owner, []Row{row}, nil); err != nil {
		t.Fatalf("record: %v", err)
	}
	if got, ok := readRow(t, pool, owner, row.Key); !ok || *got.subject != "Offerta" || *got.from != "Bob <bob@x.it>" || *got.lead != "Ciao a tutti" {
		t.Fatalf("row = %+v", got)
	}
}

// I4: the accounts the alerts know are a set, kept per person.
func TestTheLedgerRemembersTheAccountsItKnows(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := NewStore(pool)
	ctx := context.Background()
	owner := pgtest.SeedIdentity(t, pool, "mailalert")
	if known, err := store.Known(ctx, owner); err != nil || len(known) != 0 {
		t.Fatalf("known before any switch-on = %v, %v", known, err)
	}
	for _, learned := range [][]string{{"a1", "a2"}, {"a2", "a3"}, nil} {
		if _, err := store.Record(ctx, owner, nil, learned); err != nil {
			t.Fatal(err)
		}
	}
	known, err := store.Known(ctx, owner)
	if err != nil || len(known) != 3 || !known["a1"] || !known["a2"] || !known["a3"] {
		t.Fatalf("known = %v, %v", known, err)
	}
	if other, err := store.Known(ctx, pgtest.SeedIdentity(t, pool, "mailalert")); err != nil || len(other) != 0 {
		t.Fatalf("another identity knows %v, %v", other, err)
	}
	defaults := Settings{Threshold: DefaultThreshold}
	if got, err := store.Get(ctx, owner); err != nil || got != defaults {
		t.Fatalf("learning an account changed the settings: %+v, %v", got, err)
	}
}
