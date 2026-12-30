//go:build db_integration

package main

import (
	"context"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// aura.service may start this service before the updater has copied the old database: it must end there,
// before it makes or drops a table.
func TestTheServiceWaitsForTheCopy(t *testing.T) {
	t.Chdir("../../internal/crm/crmdb") // from where crmtest finds the recorded rows
	address := crmtest.RecordedDatabase(t)
	pool := crmtest.Open(t, address)
	for _, sql := range []string{"DROP TABLE aura_crm_migrations", string(crmtest.File(t, "unused.sql"))} {
		if _, err := pool.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	parsed, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := parsed.User.Password()
	has := func(table string) (there bool) {
		if err := pool.QueryRow(t.Context(), "SELECT to_regclass('public.' || $1) IS NOT NULL", table).Scan(&there); err != nil {
			t.Fatal(err)
		}
		return there
	}
	start := func(copied string) error {
		setEnv(t, map[string]string{"AURA_CRM_DB_URL": address, "AURA_CRM_DB_PASSWORD": secret, "AURA_CRM_LISTEN": "127.0.0.1:0", "AURA_CRM_COPIED": copied})
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		return run(ctx, slog.New(slog.DiscardHandler))
	}

	for _, unsaid := range []string{"", "0"} {
		if err := start(unsaid); err == nil || !strings.Contains(err.Error(), "AURA_CRM_COPIED=1") {
			t.Fatalf("run with AURA_CRM_COPIED=%q = %v, want it to wait for the copy", unsaid, err)
		}
	}
	if !has("imports") || has("aura_crm_migrations") {
		t.Fatal("the refused start made or dropped a table")
	}
	if err := start("1"); err != nil {
		t.Fatalf("run after the copy = %v", err)
	}
	if has("imports") || !has("aura_crm_migrations") {
		t.Fatal("after the copy the unused tables are still there")
	}
}
