//go:build db_integration

package cron

import (
	"context"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/google/uuid"
)

// 0171 drops approval_reminded_at from a table that holds a stamped row, and its down brings the
// column back as 0051 made it: a nullable timestamptz, NULL on every row.
func TestTheReminderColumnMigratesBothWays(t *testing.T) {
	migrateURL := disposableMigrateURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	positionDisposableMigration(t, ctx, migrateURL, 170)
	pool, err := db.Open(ctx, &db.Config{URL: migrateURL})
	if err != nil {
		t.Fatalf("open disposable database: %v", err)
	}
	defer pool.Close()
	task := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.scheduler_tasks
		(id, kind, schedule_kind, every_minutes, tz, payload, status, next_run_at, notify_route, identity_id, approval_reminded_at)
		VALUES ($1, 'reminder', 'every', 60, 'UTC', '{}', 'active', now(), 'none', $2, now())`, task, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	column := func() (dataType, nullable string) {
		t.Helper()
		err := pool.QueryRow(ctx, `SELECT coalesce(max(data_type), ''), coalesce(max(is_nullable), '')
			FROM information_schema.columns
			WHERE table_schema = 'aura' AND table_name = 'scheduler_tasks' AND column_name = 'approval_reminded_at'`).
			Scan(&dataType, &nullable)
		if err != nil {
			t.Fatal(err)
		}
		return dataType, nullable
	}

	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("apply 0171 over a stamped row: %v", err)
	}
	if dataType, _ := column(); dataType != "" {
		t.Fatalf("after 0171 the column is still there as %s", dataType)
	}
	if err := db.MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("revert 0171: %v", err)
	}
	if dataType, nullable := column(); dataType != "timestamp with time zone" || nullable != "YES" {
		t.Fatalf("after the down the column is %q nullable=%q, want a nullable timestamptz", dataType, nullable)
	}
	var stamped bool
	if err := pool.QueryRow(ctx, `SELECT approval_reminded_at IS NOT NULL FROM aura.scheduler_tasks WHERE id = $1`, task).Scan(&stamped); err != nil {
		t.Fatal(err)
	}
	if stamped {
		t.Fatal("the down restored a stamp, want NULL: the row was never reminded since")
	}
	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("re-apply 0171: %v", err)
	}
	if dataType, _ := column(); dataType != "" {
		t.Fatalf("after re-applying 0171 the column is still there as %s", dataType)
	}
}
