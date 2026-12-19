//go:build db_integration

package cron

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/db"
)

// 0182 both ways with rows in it: down settles a refused mail as a capped one, alerted or not, and
// drops the stretch's cause; up takes the refused verdicts and the cause again, and the cause takes
// only what the alerts write.
func TestTheMailAlertRefusedVerdictMigratesBothWays(t *testing.T) {
	migrateURL := disposableMigrateURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	positionDisposableMigration(t, ctx, migrateURL, 182)
	pool, err := db.Open(ctx, &db.Config{URL: migrateURL})
	if err != nil {
		t.Fatalf("open disposable database: %v", err)
	}
	defer pool.Close()
	owner := uuid.NewString()
	if _, err := pool.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1, 'refused', 'user')`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO aura.mail_alert_ledger (identity_id, account, message_id, received_at, verdict)
		VALUES ($1, 'a', 'r', now(), 'baseline_rejected'), ($1, 'a', 'ra', now(), 'baseline_rejected_alerted')`, owner); err != nil {
		t.Fatalf("ledger rows under 0182: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO aura.mail_alert_settings (identity_id, failing_since, failing_cause) VALUES ($1, now(), 'context')`, owner); err != nil {
		t.Fatalf("settings row under 0182: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE aura.mail_alert_settings SET failing_cause = 'gofer' WHERE identity_id = $1`, owner); err == nil {
		t.Fatal("a cause the alerts never write was kept")
	}
	if err := db.MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("revert 0182: %v", err)
	}
	verdicts := map[string]string{}
	rows, err := pool.Query(ctx, `SELECT message_id, verdict FROM aura.mail_alert_ledger WHERE identity_id = $1`, owner)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id, verdict string
		if err := rows.Scan(&id, &verdict); err != nil {
			t.Fatal(err)
		}
		verdicts[id] = verdict
	}
	if rows.Err() != nil || verdicts["r"] != "baseline_cap" || verdicts["ra"] != "baseline_cap_alerted" {
		t.Fatalf("after the down: %v, %v", verdicts, rows.Err())
	}
	if err := db.MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("re-apply 0182: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE aura.mail_alert_ledger SET verdict = 'baseline_rejected' WHERE identity_id = $1 AND message_id = 'r'`, owner); err != nil {
		t.Fatalf("the refused verdict after the up: %v", err)
	}
	var cause *string
	if err := pool.QueryRow(ctx, `SELECT failing_cause FROM aura.mail_alert_settings WHERE identity_id = $1`, owner).Scan(&cause); err != nil || cause != nil {
		t.Fatalf("the cause after the up: %v, %v", cause, err)
	}
}
