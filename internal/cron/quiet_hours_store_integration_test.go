//go:build db_integration

package cron

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
)

// quietHoursMigration is the migration that adds aura.identity_quiet_hours.
const quietHoursMigration = 180

func seedQuietPerson(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user')`, id, "quiet-hours-"+id[:8]); err != nil {
		t.Fatalf("seed identity: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM aura.identities WHERE id = $1`, id) })
	return id
}

// A window goes to Postgres and back as it was set, a new one replaces it, and none turns it off.
// Another person neither reads it nor writes it: the row is under RLS.
func TestQuietHoursStoreRoundTrip(t *testing.T) {
	pool := migratedPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	s := New(pool)
	a, b := seedQuietPerson(t, pool), seedQuietPerson(t, pool)

	read := func(id string) (QuietWindow, bool) {
		t.Helper()
		w, ok, err := s.QuietWindow(ctx, id)
		if err != nil {
			t.Fatalf("QuietWindow(%s): %v", id, err)
		}
		return w, ok
	}
	if _, ok := read(a); ok {
		t.Fatal("a person who never chose has a window")
	}
	for _, want := range []QuietWindow{mustWindow(t, "22:00", "07:00"), mustWindow(t, "00:00", "23:59")} {
		if err := s.SetQuietWindow(ctx, a, &want, time.UTC); err != nil {
			t.Fatalf("SetQuietWindow: %v", err)
		}
		if got, ok := read(a); !ok || got != want {
			t.Fatalf("read back %+v, %v; want %+v", got, ok, want)
		}
	}
	if _, ok := read(b); ok {
		t.Fatal("B reads A's window")
	}
	theirs := mustWindow(t, "13:00", "14:00")
	if err := s.SetQuietWindow(ctx, b, &theirs, time.UTC); err != nil {
		t.Fatalf("B's own window: %v", err)
	}
	if got, _ := read(a); got != mustWindow(t, "00:00", "23:59") {
		t.Fatalf("B's write moved A's window to %+v", got)
	}

	err := db.WithIdentityTxRaw(ctx, pool, b, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE aura.identity_quiet_hours SET start_min = 0 WHERE identity_id = $1`, a)
		if err == nil && tag.RowsAffected() != 0 {
			t.Errorf("B updated %d of A's rows", tag.RowsAffected())
		}
		return err
	})
	if err != nil {
		t.Fatalf("B's update: %v", err)
	}
	if err := db.WithIdentityTxRaw(ctx, pool, b, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO aura.identity_quiet_hours (identity_id, start_min, end_min) VALUES ($1, 1, 2)
ON CONFLICT (identity_id) DO UPDATE SET start_min = 1`, a)
		return err
	}); err == nil {
		t.Fatal("B wrote a row for A")
	}

	if err := s.SetQuietWindow(ctx, a, nil, time.UTC); err != nil {
		t.Fatalf("turn off: %v", err)
	}
	if _, ok := read(a); ok {
		t.Fatal("still quiet after turning it off")
	}
	if _, ok := read(b); !ok {
		t.Fatal("A turning theirs off turned B's off")
	}
}

// The table refuses what is not a window, whoever writes it.
func TestQuietHoursTableRefusesWhatIsNotAWindow(t *testing.T) {
	pool := migratedPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	a := seedQuietPerson(t, pool)
	for _, bad := range [][2]int{{600, 600}, {1440, 0}, {0, 1440}, {-1, 60}} {
		err := db.WithIdentityTxRaw(ctx, pool, a, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO aura.identity_quiet_hours (identity_id, start_min, end_min) VALUES ($1, $2, $3)`,
				a, bad[0], bad[1])
			return err
		})
		if err == nil {
			t.Errorf("the table took %v", bad)
		}
	}
}

// The migration reverts and re-applies, and its rows leave with their person.
func TestTheQuietHoursMigrateBothWays(t *testing.T) {
	migrateURL := disposableMigrateURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	positionDisposableMigration(t, ctx, migrateURL, quietHoursMigration)
	pool, err := db.Open(ctx, &db.Config{URL: migrateURL})
	if err != nil {
		t.Fatalf("open disposable database: %v", err)
	}
	defer pool.Close()
	owner := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, 'quiet', 'user')`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO aura.identity_quiet_hours (identity_id, start_min, end_min) VALUES ($1, 1320, 420)`, owner); err != nil {
		t.Fatalf("a window under the migration: %v", err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM aura.identities WHERE id = $1`, owner); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM aura.identity_quiet_hours`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("rows after the person left: %d, %v", left, err)
	}
	if err := db.MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("revert: %v", err)
	}
	var table *string
	if err := pool.QueryRow(ctx, `SELECT to_regclass('aura.identity_quiet_hours')::text`).Scan(&table); err != nil || table != nil {
		t.Fatalf("after the revert the table is %v, %v", table, err)
	}
	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("re-apply: %v", err)
	}
}
