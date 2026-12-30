//go:build db_integration

// The live-Postgres tier of the follow-ups: one row per conversation, the cap under a race, the
// compare-and-swap, and one person's rows out of another's reach.
//
//	go test -tags db_integration -run 'TestUpsert|TestRowsStay|TestTransition|TestSweep' ./internal/mailfollow/
package mailfollow

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/identityctx"
)

func storeFor(t *testing.T) (*Store, string) {
	t.Helper()
	pool := pgtest.MigratedPool(t)
	return NewStore(pool), pgtest.SeedIdentity(t, pool, "mailfollow")
}

var t0 = time.Date(2026, 12, 18, 9, 30, 15, 123456789, time.UTC)

func conversation(thread string) Follow {
	return Follow{
		Account: "a1", ThreadID: thread, AnchorID: "41", Counterpart: "Mario Rossi", Subject: "Ricambi è",
		AnchorAt: t0, LineAt: t0, Deadline: t0.Add(72 * time.Hour),
	}
}

func upsert(t *testing.T, s *Store, owner string, f Follow) Follow {
	t.Helper()
	got, err := s.Upsert(context.Background(), owner, f)
	if err != nil {
		t.Fatalf("upsert %s: %v", f.ThreadID, err)
	}
	return got
}

func list(t *testing.T, s *Store, owner string) []Follow {
	t.Helper()
	got, err := s.List(context.Background(), owner, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func move(t *testing.T, s *Store, owner string, id int64, from, to State, deadline, lineAt time.Time) bool {
	t.Helper()
	ok, err := s.Transition(context.Background(), owner, id, from, to, deadline, lineAt)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}

func micro(at time.Time) time.Time { return at.Truncate(time.Microsecond) }

func TestUpsertKeepsOneRowPerConversation(t *testing.T) {
	s, owner := storeFor(t)
	first := conversation("t-1")
	first.Origin = uuid.NewString()
	got := upsert(t, s, owner, first)
	if got.ID == 0 || got.State != StateOpen || got.Origin != first.Origin || got.Subject != first.Subject ||
		got.Counterpart != first.Counterpart || !got.AnchorAt.Equal(micro(t0)) || !got.Deadline.Equal(micro(first.Deadline)) {
		t.Fatalf("stored %+v", got)
	}

	older := conversation("t-1")
	older.AnchorID, older.AnchorAt, older.LineAt = "12", t0.Add(-time.Hour), t0.Add(-time.Hour)
	older.Deadline = t0.Add(96 * time.Hour)
	again := upsert(t, s, owner, older)
	rows := list(t, s, owner)
	if len(rows) != 1 || again.ID != got.ID || rows[0] != again {
		t.Fatalf("rows %+v", rows)
	}
	if !again.Deadline.Equal(micro(older.Deadline)) || again.AnchorID != "12" || !again.LineAt.Equal(micro(t0)) {
		t.Fatalf("second upsert %+v", again)
	}
	if again.Origin != first.Origin {
		t.Fatalf("a follow with no conversation must keep the one it had: %q", again.Origin)
	}

	if !move(t, s, owner, got.ID, StateOpen, StateDropped, time.Time{}, time.Time{}) {
		t.Fatal("open to dropped")
	}
	if reopened := upsert(t, s, owner, conversation("t-1")); reopened.State != StateOpen || reopened.ID != got.ID {
		t.Fatalf("reopened %+v", reopened)
	}
}

func fill(t *testing.T, s *Store, owner string, n int) []Follow {
	t.Helper()
	out := make([]Follow, 0, n)
	for i := range n {
		out = append(out, upsert(t, s, owner, conversation("t-"+strconv.Itoa(i))))
	}
	return out
}

func TestUpsertRefusesTheFiftyFirst(t *testing.T) {
	s, owner := storeFor(t)
	rows := fill(t, s, owner, MaxOpen)
	if _, err := s.Upsert(context.Background(), owner, conversation("over")); !errors.Is(err, ErrTooMany) {
		t.Fatalf("the 51st: %v", err)
	}
	if got := list(t, s, owner); len(got) != MaxOpen {
		t.Fatalf("%d rows after the refusal", len(got))
	}
	upsert(t, s, owner, conversation("t-0")) // moving an open row's deadline adds nothing
	move(t, s, owner, rows[1].ID, StateOpen, StateDropped, time.Time{}, time.Time{})
	upsert(t, s, owner, conversation("over")) // a closed row does not count
	if _, err := s.Upsert(context.Background(), owner, conversation("t-1")); !errors.Is(err, ErrTooMany) {
		t.Fatalf("reopening by a follow at the cap: %v", err)
	}
}

func race(n int, f func(i int) error) []error {
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-start
			errs[i] = f(i)
		})
	}
	close(start)
	wg.Wait()
	return errs
}

func TestUpsertHoldsTheCapUnderARace(t *testing.T) {
	s, owner := storeFor(t)
	fill(t, s, owner, MaxOpen-1)
	errs := race(8, func(i int) error {
		_, err := s.Upsert(context.Background(), owner, conversation("race-"+strconv.Itoa(i)))
		return err
	})
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, ErrTooMany):
			t.Fatal(err)
		}
	}
	if won != 1 || len(list(t, s, owner)) != MaxOpen {
		t.Fatalf("%d won, %d rows", won, len(list(t, s, owner)))
	}
}

func TestUpsertOfOneConversationTwiceAtOnceKeepsOneRow(t *testing.T) {
	s, owner := storeFor(t)
	for _, err := range race(8, func(int) error {
		_, err := s.Upsert(context.Background(), owner, conversation("same"))
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := list(t, s, owner); len(got) != 1 {
		t.Fatalf("rows %+v", got)
	}
}

func TestRowsStayInTheirIdentity(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	s := NewStore(pool)
	a, b := pgtest.SeedIdentity(t, pool, "mailfollow"), pgtest.SeedIdentity(t, pool, "mailfollow")
	row := upsert(t, s, a, conversation("t-1"))
	if got := list(t, s, b); len(got) != 0 {
		t.Fatalf("B lists %+v", got)
	}
	if move(t, s, b, row.ID, StateOpen, StateDropped, time.Time{}, time.Time{}) {
		t.Fatal("B moved A's row")
	}
	if got := list(t, s, a); len(got) != 1 || got[0] != row {
		t.Fatalf("A's row changed: %+v", got)
	}
	// RLS alone, with no identity_id predicate in the statements.
	ctx := context.Background()
	// A is the positive control: a mistyped setting would hide the row from both.
	for identity, want := range map[string]int64{a: 1, b: 0} {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT set_config('app.current_identity', $1, true)`, identity); err != nil {
			t.Fatal(err)
		}
		tag, err := tx.Exec(ctx, `UPDATE aura.mail_follows SET state = 'dropped' WHERE id = $1`, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		var n int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM aura.mail_follows WHERE id = $1`, row.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want || tag.RowsAffected() != want {
			t.Errorf("%s read %d and wrote %d of A's rows, want %d", identity, n, tag.RowsAffected(), want)
		}
		if err := tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTransitionIsCompareAndSwap(t *testing.T) {
	s, owner := storeFor(t)
	row := upsert(t, s, owner, conversation("t-1"))
	if !move(t, s, owner, row.ID, StateOpen, StateDropped, time.Time{}, time.Time{}) {
		t.Fatal("open to dropped")
	}
	if move(t, s, owner, row.ID, StateOpen, StateDropped, time.Time{}, time.Time{}) {
		t.Fatal("the second open to dropped must lose")
	}
	got := list(t, s, owner)[0]
	if got.State != StateDropped || !got.Deadline.Equal(row.Deadline) || !got.LineAt.Equal(row.LineAt) ||
		!got.ChangedAt.After(row.ChangedAt) {
		t.Fatalf("zero times must leave their columns: %+v", got)
	}
	deadline, line := t0.Add(240*time.Hour), t0.Add(time.Hour)
	if !move(t, s, owner, row.ID, StateDropped, StateOpen, deadline, line) {
		t.Fatal("dropped to open")
	}
	move(t, s, owner, row.ID, StateOpen, StateAnswered, time.Time{}, t0.Add(-time.Hour))
	got = list(t, s, owner)[0]
	if !got.Deadline.Equal(micro(deadline)) || !got.LineAt.Equal(micro(line)) {
		t.Fatalf("deadline %s, line %s: line_at never moves back", got.Deadline, got.LineAt)
	}
}

func TestRowsStayOrderedOpenThenRecentlyClosed(t *testing.T) {
	s, owner := storeFor(t)
	later, sooner, closed := conversation("later"), conversation("sooner"), conversation("closed")
	later.Deadline = t0.Add(200 * time.Hour)
	upsert(t, s, owner, later)
	row := upsert(t, s, owner, closed)
	upsert(t, s, owner, sooner)
	move(t, s, owner, row.ID, StateOpen, StateDropped, time.Time{}, time.Time{})
	got := list(t, s, owner)
	if len(got) != 3 || got[0].ThreadID != "sooner" || got[1].ThreadID != "later" || got[2].ThreadID != "closed" {
		t.Fatalf("order %+v", got)
	}
	recent, err := s.List(context.Background(), owner, time.Now().Add(time.Hour))
	if err != nil || len(recent) != 2 {
		t.Fatalf("closed before the bound must be left out: %+v, %v", recent, err)
	}
}

func only(t *testing.T, s *Store, owner string) Follow {
	t.Helper()
	got := list(t, s, owner)
	if len(got) != 1 {
		t.Fatalf("rows %+v", got)
	}
	return got[0]
}

func TestSweepOutageColumnsRoundTripAndClaimOnce(t *testing.T) {
	s, owner := storeFor(t)
	upsert(t, s, owner, conversation("t-1"))
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.MarkFailing(ctx, owner, "a1", t0))
	must(s.MarkFailing(ctx, owner, "a1", t0.Add(time.Hour)))
	if got := only(t, s, owner); !got.FailingSince.Equal(micro(t0)) || !got.FailureNotice.IsZero() {
		t.Fatalf("the outage keeps its start: %+v", got)
	}
	var claims atomic.Int32
	for _, err := range race(8, func(int) error {
		claimed, err := s.ClaimOutageNotice(ctx, owner, "a1", t0.Add(2*time.Hour), t0.Add(-22*time.Hour))
		if claimed {
			claims.Add(1)
		}
		return err
	}) {
		must(err)
	}
	if claims.Load() != 1 {
		t.Fatalf("%d claims", claims.Load())
	}
	must(s.ClearFailing(ctx, owner, "a1"))
	got := only(t, s, owner)
	if !got.FailingSince.IsZero() || !got.FailureNotice.Equal(micro(t0.Add(2*time.Hour))) {
		t.Fatalf("a good read ends the outage and keeps the day: %+v", got)
	}
	must(s.MarkFailing(ctx, owner, "a1", t0))
	if again := upsert(t, s, owner, conversation("t-1")); !again.FailingSince.IsZero() {
		t.Fatalf("following again starts clean: %+v", again)
	}
}

// An account's outage is told once a day, on whichever rows it has: a conversation followed after the
// told one was stopped takes over the day, not the outage's start.
func TestUpsertTakesOverTheDayOfItsAccountsOutage(t *testing.T) {
	s, owner := storeFor(t)
	told := upsert(t, s, owner, conversation("t-1"))
	ctx := context.Background()
	if err := s.MarkFailing(ctx, owner, "a1", t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimOutageNotice(ctx, owner, "a1", t0.Add(2*time.Hour), t0.Add(-22*time.Hour)); err != nil {
		t.Fatal(err)
	}
	move(t, s, owner, told.ID, StateOpen, StateDropped, time.Time{}, time.Time{})

	for _, thread := range []string{"t-2", "t-1"} {
		got := upsert(t, s, owner, conversation(thread))
		if !got.FailureNotice.Equal(micro(t0.Add(2*time.Hour))) || !got.FailingSince.IsZero() {
			t.Fatalf("%s: %+v", thread, got)
		}
	}
	other := conversation("t-3")
	other.Account = "a2"
	if got := upsert(t, s, owner, other); !got.FailureNotice.IsZero() {
		t.Fatalf("another account's day: %+v", got)
	}
	if claimed, err := s.ClaimOutageNotice(ctx, owner, "a1", t0.Add(3*time.Hour), t0.Add(-21*time.Hour)); err != nil || claimed {
		t.Fatalf("told again the same day: %v, %v", claimed, err)
	}
}

func TestSweepMovesTheLineOnlyForwardOnAnOpenRow(t *testing.T) {
	s, owner := storeFor(t)
	row := upsert(t, s, owner, conversation("t-1"))
	ctx := context.Background()
	for _, behind := range []time.Time{t0, t0.Add(-time.Hour)} {
		if err := s.MoveLine(ctx, owner, row.ID, behind, t0.Add(48*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if got := only(t, s, owner); got != row {
			t.Fatalf("a line that is not behind stays: %+v", got)
		}
	}
	if err := s.MoveLine(ctx, owner, row.ID, t0.Add(time.Hour), t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	got := only(t, s, owner)
	if !got.LineAt.Equal(micro(t0.Add(2*time.Hour))) || !got.ChangedAt.Equal(row.ChangedAt) {
		t.Fatalf("moved %+v", got)
	}
}

func TestSweepPrunesOnlyOldClosedRows(t *testing.T) {
	s, owner := storeFor(t)
	open := upsert(t, s, owner, conversation("open"))
	closed := upsert(t, s, owner, conversation("closed"))
	move(t, s, owner, closed.ID, StateOpen, StateAnswered, time.Time{}, time.Time{})
	ctx := context.Background()
	if err := s.Prune(ctx, owner, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := list(t, s, owner); len(got) != 2 {
		t.Fatalf("a row closed just now stays: %+v", got)
	}
	if err := s.Prune(ctx, owner, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := only(t, s, owner); got.ID != open.ID {
		t.Fatalf("left %+v", got)
	}
}

// ownerMail answers for a seeded identity as fakeGofer does for its fixed one.
type ownerMail struct{ *fakeGofer }

func (m ownerMail) Call(ctx context.Context, tool string, args map[string]any) (string, error) {
	return m.fakeGofer.Call(identityctx.WithIdentityID(ctx, tickOwner), tool, args)
}

// The sweep over the real store: a reply is told once, two ticks at once included.
func TestSweepTellsAReplyOnceFromPostgres(t *testing.T) {
	s, owner := storeFor(t)
	f := conversation("t-1")
	f.AnchorID, f.LineAt = "a1/t-1", time.Now().Add(-2*time.Hour)
	upsert(t, s, owner, f)
	mail := newGofer()
	replyFrom(mail, "a1", "t-1", "Ada", time.Now().Add(-time.Hour))
	w := &Watch{Store: s, Mail: ownerMail{mail}}
	notices := make(chan string, 2)
	for _, err := range race(2, func(int) error {
		out, err := w.Tick(context.Background(), owner)
		notices <- out.Notice
		return err
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	if both := <-notices + <-notices; both != "Ada ha risposto alla tua mail «Ricambi è»." {
		t.Fatalf("told %q", both)
	}
}
