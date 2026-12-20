//go:build db_integration

package activity

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/mailalert"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// approvalSeed parks and decides cards on the app pool, each in its owner's identity transaction,
// so RLS applies to the seeding as it does to the read.
type approvalSeed struct {
	t     *testing.T
	ctx   context.Context
	pool  *pgxpool.Pool
	store *toolapprovals.Store
	seq   int
}

func (s *approvalSeed) exec(owner, sql string, args ...any) {
	s.t.Helper()
	if err := db.WithIdentityTxRaw(s.ctx, s.pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(s.ctx, sql, args...)
		return err
	}); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
}

func (s *approvalSeed) conversation(owner string) string {
	id := uuid.NewString()
	s.exec(owner, `INSERT INTO aura.conversations (id, identity_id) VALUES ($1, $2)`, id, owner)
	return id
}

// park writes a pending card and returns its pause token.
func (s *approvalSeed) park(owner, conv string) string {
	s.t.Helper()
	s.seq++
	token := uuid.NewString()
	in := toolapprovals.Input{
		IdentityID: owner, ConversationID: conv, PauseToken: token, ToolCallID: "call-" + token[:8],
		AssistantSeq: s.seq, ToolName: "mail_send", Source: toolapprovals.SourceGateway,
		ExecuteArgs: json.RawMessage(`{"to": "me@example.com"}`), Fingerprint: strings.Repeat("a", 64),
		Brief: "[aura-misura] invio mail", Title: seedTitle, Recipients: "me@example.com, ••••",
	}
	if err := db.WithIdentityTx(s.ctx, s.pool, owner, func(q *sqlc.Queries) error {
		return s.store.InsertTx(s.ctx, q, in)
	}); err != nil {
		s.t.Fatalf("park: %v", err)
	}
	return token
}

// decide answers a pending card and moves its decision to at.
func (s *approvalSeed) decide(owner, token string, to toolapprovals.Status, scope string, at time.Time) string {
	s.t.Helper()
	var rec toolapprovals.Record
	if err := db.WithIdentityTx(s.ctx, s.pool, owner, func(q *sqlc.Queries) error {
		var err error
		rec, err = s.store.DecideTx(s.ctx, q, toolapprovals.Decision{PauseToken: token, To: to, Scope: scope, OperatorID: owner})
		return err
	}); err != nil {
		s.t.Fatalf("decide: %v", err)
	}
	s.exec(owner, `UPDATE aura.tool_approvals SET decided_at = $2 WHERE id = $1`, rec.ID, at)
	return rec.ID
}

func (s *approvalSeed) count(owner, sql string, args ...any) int {
	s.t.Helper()
	var n int
	if err := db.WithIdentityTxRaw(s.ctx, s.pool, owner, func(tx pgx.Tx) error {
		return tx.QueryRow(s.ctx, sql, args...).Scan(&n)
	}); err != nil {
		s.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// seedTitle is a server's title in another script, with a quote and a dash, for the round trip.
const seedTitle = "Invia un messaggio — «prova» ✉"

func approvalIDs(rows []Row) []string {
	var ids []string
	for _, row := range rows {
		if row.Kind == "approval" {
			ids = append(ids, row.ID)
		}
	}
	return ids
}

func TestSnapshotApprovalsTwoIdentities(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	seed := &approvalSeed{t: t, ctx: ctx, pool: pool, store: toolapprovals.NewStore(pool)}
	a, b := pgtest.SeedIdentity(t, pool, "activity-a"), pgtest.SeedIdentity(t, pool, "activity-b")
	convA, convB := seed.conversation(a), seed.conversation(b)

	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	// A fixed clock: the first minute after the real midnight would put B's card in the future.
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, loc)
	today, yesterday := Days(now, loc)
	todayID := seed.decide(a, seed.park(a, convA), toolapprovals.StatusAccepted, "always", today.From)
	yesterdayID := seed.decide(a, seed.park(a, convA), toolapprovals.StatusExpired, "", yesterday.From.Add(time.Hour))
	seed.park(a, convA)
	tokenB := seed.park(b, convB)
	seed.decide(b, tokenB, toolapprovals.StatusDeclined, "", today.From.Add(time.Minute))

	reader := Reader{
		Scheduler: cron.New(pool),
		Approvals: seed.store,
		Mail:      mailalert.NewStore(pool),
		Zone:      func(context.Context, string) *time.Location { return loc },
		Now:       func() time.Time { return now },
	}
	snap, err := reader.Snapshot(ctx, a)
	if err != nil {
		t.Fatalf("Snapshot(A): %v", err)
	}
	if got := approvalIDs(snap.Days[0].Approvals); len(got) != 1 || got[0] != todayID {
		t.Errorf("A today = %v, want only %s (decided at local midnight)", got, todayID)
	}
	if got := approvalIDs(snap.Days[1].Approvals); len(got) != 1 || got[0] != yesterdayID {
		t.Errorf("A yesterday = %v, want only %s", got, yesterdayID)
	}
	if got := approvalIDs(append(snap.Days[0].Rows, snap.Days[1].Rows...)); len(got) != 0 {
		t.Errorf("approvals among the runs: %v", got)
	}
	row := snap.Days[0].Approvals[0]
	if row.Status != "accepted" || row.Scope != "always" || row.ToolName != "mail_send" || row.Brief != "[aura-misura] invio mail" || row.ConversationID != convA {
		t.Errorf("A today row = %+v", row)
	}
	if row.Title != seedTitle || row.Recipients != "me@example.com, ••••" {
		t.Errorf("title, recipients = %q, %q; want them back as parked", row.Title, row.Recipients)
	}

	snapB, err := reader.Snapshot(ctx, b)
	if err != nil {
		t.Fatalf("Snapshot(B): %v", err)
	}
	if got := approvalIDs(snapB.Days[0].Approvals); len(got) != 1 || snapB.Days[0].Approvals[0].Status != "declined" {
		t.Errorf("B today = %+v, want its one declined card", snapB.Days[0].Approvals)
	}

	// The isolation does not rest on the query's identity predicate: with none, A's transaction
	// still sees its own three cards and not B's.
	if n := seed.count(a, `SELECT count(*) FROM aura.tool_approvals`); n != 3 {
		t.Errorf("A sees %d cards with no identity predicate, want its own 3", n)
	}
	if n := seed.count(a, `SELECT count(*) FROM aura.tool_approvals WHERE pause_token = $1`, tokenB); n != 0 {
		t.Errorf("A sees B's card through RLS")
	}
}

// pause writes the card's pause row with its resume context, as the runner's park does.
func (s *approvalSeed) pause(owner, conv, token string, resume json.RawMessage) {
	s.exec(owner, `INSERT INTO aura.paused_states (token, conversation_id, kind, question, tool_call_id, resume_context)
		VALUES ($1, $2, 'approval', 'Approvi?', 'call', $3)`, token, conv, resume)
}

func cardContext(t *testing.T, p approvaltext.Presentation) json.RawMessage {
	t.Helper()
	raw, err := approvaltext.ToolApprovalContext("mail_send", p)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The outcome of an accepted call and the card's own arguments survive the decision and come back
// as stored: a failed call reads failed, its multi-line unicode arguments one per line with the
// mask kept and the counts of what the card's limit cut; a card whose pause is gone, or that is not a gateway card, has no details.
func TestSnapshotApprovalOutcomeAndDetailsRoundTrip(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	seed := &approvalSeed{t: t, ctx: ctx, pool: pool, store: toolapprovals.NewStore(pool)}
	owner := pgtest.SeedIdentity(t, pool, "activity-outcome")
	conv := seed.conversation(owner)
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, loc)
	today, _ := Days(now, loc)

	args := "to: José <jose@example.com>\nsubject: «prova» ✉\nbody: prima riga\n  seconda riga — fine\npassword: ••••"
	failedToken := seed.park(owner, conv)
	seed.pause(owner, conv, failedToken, cardContext(t, approvaltext.Presentation{Key: approvaltext.GatewayKey,
		Params: map[string]string{"tool": "mail_send", "risk": "external_send", "args": args, "omitted": "1200", "omitted_args": "2"}}))
	failedID := seed.decide(owner, failedToken, toolapprovals.StatusAccepted, "once", today.From.Add(time.Hour))
	if err := seed.store.Transition(ctx, owner, failedID, toolapprovals.StatusAccepted, toolapprovals.StatusRunning); err != nil {
		t.Fatal(err)
	}
	if err := db.WithIdentityTx(ctx, pool, owner, func(q *sqlc.Queries) error {
		return seed.store.FinishTx(ctx, q, failedID, toolapprovals.StatusRunning, toolapprovals.StatusDone, toolapprovals.CallFailed)
	}); err != nil {
		t.Fatalf("finish as failed: %v", err)
	}
	prunedID := seed.decide(owner, seed.park(owner, conv), toolapprovals.StatusDeclined, "", today.From.Add(2*time.Hour))
	shellToken := seed.park(owner, conv)
	seed.pause(owner, conv, shellToken, cardContext(t, approvaltext.Presentation{Key: approvaltext.ShellKey,
		Params: map[string]string{"cwd": "/workspace", "command": "rm -rf x", "digest": "abc"}}))
	shellID := seed.decide(owner, shellToken, toolapprovals.StatusDeclined, "", today.From.Add(3*time.Hour))

	snap, err := Reader{
		Scheduler: cron.New(pool), Approvals: seed.store, Mail: mailalert.NewStore(pool),
		Zone: func(context.Context, string) *time.Location { return loc }, Now: func() time.Time { return now },
	}.Snapshot(ctx, owner)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	rows := map[string]Row{}
	for _, row := range snap.Days[0].Approvals {
		rows[row.ID] = row
	}
	if got := rows[failedID]; got.Status != "done" || !got.Failed || got.Details != args || got.OmittedChars != 1200 || got.OmittedArgs != 2 {
		t.Errorf("failed card = %s, failed %v, details %q cut %d/%d; want done, failed, %q cut 1200/2",
			got.Status, got.Failed, got.Details, got.OmittedChars, got.OmittedArgs, args)
	}
	for _, id := range []string{prunedID, shellID} {
		if got := rows[id]; got.Failed || got.Details != "" || got.Brief == "" {
			t.Errorf("card %s = failed %v, details %q, brief %q; want no details and the brief to fall back to", id, got.Failed, got.Details, got.Brief)
		}
	}
	err = db.WithIdentityTxRaw(ctx, pool, owner, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE aura.tool_approvals SET failed = true WHERE id = $1`, prunedID)
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "tool_approvals_failed_is_done") {
		t.Errorf("marking a declined card failed = %v, want the CHECK to refuse it", err)
	}
}

// ledgerRow writes one mail-alert ledger row as its owner, judged at the given instant.
func (s *approvalSeed) ledgerRow(owner, id, verdict string, from, subject, feedback any, judged time.Time) {
	s.exec(owner, `INSERT INTO aura.mail_alert_ledger
		(identity_id, account, message_id, received_at, verdict, from_address, subject, feedback, judged_at)
		VALUES ($1, 'me@example.com', $2, $3, $4, $5, $6, $7, $3)`, owner, id, judged, verdict, from, subject, feedback)
}

func rowsOfKind(rows []Row, kind string) []Row {
	var out []Row
	for _, row := range rows {
		if row.Kind == kind {
			out = append(out, row)
		}
	}
	return out
}

func mailReader(pool *pgxpool.Pool, seed *approvalSeed, loc *time.Location, now time.Time) Reader {
	return Reader{
		Scheduler: cron.New(pool), Approvals: seed.store, Mail: mailalert.NewStore(pool),
		Zone: func(context.Context, string) *time.Location { return loc }, Now: func() time.Time { return now },
	}
}

// Every mail that reached the person is a row, whichever way its verdict came; a quiet or seen one
// is not, another person's never is, and a missing sender or subject, and an instant exactly at the
// local midnight, come back as stored.
func TestSnapshotMailAlerts(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	seed := &approvalSeed{t: t, ctx: ctx, pool: pool, store: toolapprovals.NewStore(pool)}
	a, b := pgtest.SeedIdentity(t, pool, "activity-mail-a"), pgtest.SeedIdentity(t, pool, "activity-mail-b")
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, loc)
	today, yesterday := Days(now, loc)

	seed.ledgerRow(a, "m1", "alerted", "ada@example.com", "Contratto — «urgente» ✉", nil, today.From.Add(9*time.Hour))
	seed.ledgerRow(a, "m2", "alerted", "bob@example.com", "Fattura", "not_useful", today.From.Add(10*time.Hour))
	seed.ledgerRow(a, "m3", "baseline_cap_alerted", "cap@example.com", "Oltre il tetto", nil, today.From.Add(11*time.Hour))
	seed.ledgerRow(a, "m4", "baseline_rejected_alerted", nil, nil, nil, today.From)
	seed.ledgerRow(a, "q1", "quiet", "q@example.com", "Newsletter", nil, today.From.Add(time.Hour))
	seed.ledgerRow(a, "s1", "seen", "s@example.com", "Vecchia", nil, today.From.Add(2*time.Hour))
	seed.ledgerRow(a, "y1", "alerted", "yes@example.com", "Ieri", nil, yesterday.From.Add(time.Hour))
	seed.ledgerRow(a, "y0", "alerted", "late@example.com", "Mezzanotte di ieri", nil, today.From.Add(-time.Nanosecond))
	seed.ledgerRow(b, "b1", "alerted", "bee@example.com", "Di B", nil, today.From.Add(time.Hour))

	snap, err := mailReader(pool, seed, loc, now).Snapshot(ctx, a)
	if err != nil {
		t.Fatalf("Snapshot(A): %v", err)
	}
	got := rowsOfKind(snap.Days[0].Rows, "mail_alert")
	if len(got) != 4 {
		t.Fatalf("A today = %+v, want 4 alerts (two alerted, two baseline-alerted)", got)
	}
	bySubject := map[string]Row{}
	for _, row := range got {
		bySubject[row.Subject] = row
	}
	if r := bySubject["Contratto — «urgente» ✉"]; r.From != "ada@example.com" || r.NotUseful || r.ID == "" {
		t.Errorf("first alert = %+v", r)
	}
	if r := bySubject["Fattura"]; !r.NotUseful {
		t.Errorf("not_useful alert = %+v, want NotUseful", r)
	}
	if r := bySubject[""]; r.From != "" || !r.At.Equal(today.From) {
		t.Errorf("alert with no sender or subject, judged at local midnight = %+v, want it empty and today's", r)
	}
	if y := rowsOfKind(snap.Days[1].Rows, "mail_alert"); len(y) != 2 {
		t.Errorf("A yesterday = %+v, want its two alerts (one a nanosecond before midnight)", y)
	}
	snapB, err := mailReader(pool, seed, loc, now).Snapshot(ctx, b)
	if err != nil {
		t.Fatalf("Snapshot(B): %v", err)
	}
	if rows := rowsOfKind(snapB.Days[0].Rows, "mail_alert"); len(rows) != 1 || rows[0].Subject != "Di B" {
		t.Errorf("B today = %+v, want only its own", rows)
	}
	if n := seed.count(a, `SELECT count(*) FROM aura.mail_alert_ledger WHERE message_id = 'b1'`); n != 0 {
		t.Errorf("A sees B's ledger row through RLS")
	}
}

// An outage sits in the day it began, or in yesterday when it began before; none without
// failing_since, and none from another person's; a cause missing from the row does not hide it.
func TestSnapshotMailAlertDown(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	seed := &approvalSeed{t: t, ctx: ctx, pool: pool, store: toolapprovals.NewStore(pool)}
	owner := pgtest.SeedIdentity(t, pool, "activity-mail-down")
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, loc)
	today, yesterday := Days(now, loc)
	reader := mailReader(pool, seed, loc, now)
	down := func() (todayDown, yesterdayDown []Row) {
		t.Helper()
		snap, err := reader.Snapshot(ctx, owner)
		if err != nil {
			t.Fatalf("Snapshot: %v", err)
		}
		return rowsOfKind(snap.Days[0].Rows, "mail_alert_down"), rowsOfKind(snap.Days[1].Rows, "mail_alert_down")
	}
	set := func(since, cause any) {
		seed.exec(owner, `INSERT INTO aura.mail_alert_settings (identity_id, failing_since, failing_cause) VALUES ($1, $2, $3)
			ON CONFLICT (identity_id) DO UPDATE SET failing_since = EXCLUDED.failing_since, failing_cause = EXCLUDED.failing_cause`,
			owner, since, cause)
	}

	// Another person's outage is theirs alone.
	other := pgtest.SeedIdentity(t, pool, "activity-mail-down-other")
	seed.exec(other, `INSERT INTO aura.mail_alert_settings (identity_id, failing_since, failing_cause) VALUES ($1, $2, 'mail')`,
		other, today.From.Add(time.Hour))
	if snap, err := reader.Snapshot(ctx, other); err != nil || len(rowsOfKind(snap.Days[0].Rows, "mail_alert_down")) != 1 {
		t.Fatalf("the other person's snapshot = %+v, %v; want their outage", snap, err)
	}

	if td, yd := down(); len(td)+len(yd) != 0 {
		t.Errorf("no settings row: %+v %+v, want no outage", td, yd)
	}
	set(nil, nil)
	if td, yd := down(); len(td)+len(yd) != 0 {
		t.Errorf("failing_since NULL: %+v %+v, want no outage", td, yd)
	}
	at := today.From.Add(9*time.Hour + 40*time.Minute)
	set(at, "mail")
	td, yd := down()
	if len(td) != 1 || len(yd) != 0 || !td[0].At.Equal(at) || td[0].Cause != "mail" {
		t.Errorf("outage today = %+v, yesterday %+v; want one at 09:40 with cause mail", td, yd)
	}
	set(at, nil)
	if td, _ := down(); len(td) != 1 || td[0].Cause != "" {
		t.Errorf("outage without a cause = %+v, want it shown with no cause", td)
	}
	set(yesterday.From.Add(-72*time.Hour), "model")
	td, yd = down()
	if len(td) != 0 || len(yd) != 1 || yd[0].Cause != "model" {
		t.Errorf("outage older than yesterday: today %+v, yesterday %+v; want it once, in yesterday", td, yd)
	}
}

// A mail-alert run fires every few minutes and says nothing: twenty of them add no row.
func TestSnapshotMailAlertRunsAreSilent(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	ctx := context.Background()
	seed := &approvalSeed{t: t, ctx: ctx, pool: pool, store: toolapprovals.NewStore(pool)}
	owner := pgtest.SeedIdentity(t, pool, "activity-mail-quiet")
	loc, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, loc)
	today, _ := Days(now, loc)
	spec, err := cron.ParseSchedule("cron", "*/5 * * * *", 0, time.Time{}, "Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	task, err := cron.New(pool).CreateTask(ctx, cron.CreateTaskParams{
		Kind: cron.KindMailAlert, Spec: spec, Payload: []byte(`{}`), NextRunAt: now, NotifyRoute: "stdout",
		Status: "active", IdentityID: owner,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	for i := range 20 {
		seed.exec(owner, `INSERT INTO aura.agent_job_runs (id, task_id, status, identity_id, task_kind, started_at)
			VALUES ($1, $2, 'completed', $3, 'mail_alert', $4)`, uuid.NewString(), task.ID, owner, today.From.Add(time.Duration(i+1)*time.Minute))
	}
	// The ledger has no RLS: another package's mail-alert runs share the database.
	if n := seed.count(owner, `SELECT count(*) FROM aura.agent_job_runs WHERE task_kind = 'mail_alert' AND identity_id = $1`, owner); n != 20 {
		t.Fatalf("seeded %d quiet runs, want 20", n)
	}
	snap, err := mailReader(pool, seed, loc, now).Snapshot(ctx, owner)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(snap.Days[0].Rows) != 0 {
		t.Errorf("rows = %+v, want none from twenty quiet ticks", snap.Days[0].Rows)
	}
}
