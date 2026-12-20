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

	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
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
