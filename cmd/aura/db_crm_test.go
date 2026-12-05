package main

import (
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/db"
)

// The CRM's database needs the bootstrap connection. Without a CRM password nothing is tried; with one
// but no bootstrap credentials, migrate goes on and says why the CRM has no database; with both, a
// connection that fails fails the migrate.
func TestEnsureCRMDatabaseNeedsItsPasswordAndTheBootstrapConnection(t *testing.T) {
	unreachable := "postgres://aura:pw@127.0.0.1:1/aura?sslmode=disable&connect_timeout=2"
	cfg := &config.Config{DB: db.Config{BootstrapURL: unreachable}}
	if err := ensureCRMDatabase(t.Context(), cfg, true); err != nil {
		t.Fatalf("no CRM password: %v", err)
	}

	cfg.DB.CRMPassword = "crm-secret"
	var err error
	warning := captureStderr(t, func() { err = ensureCRMDatabase(t.Context(), cfg, false) })
	if err != nil || !strings.Contains(warning, "the CRM's database was not ensured") {
		t.Fatalf("no bootstrap: err %v, warning %q", err, warning)
	}
	if strings.Contains(warning, "crm-secret") {
		t.Fatalf("the warning prints the password: %q", warning)
	}

	if err := ensureCRMDatabase(t.Context(), cfg, true); err == nil || !strings.Contains(err.Error(), "ensure crm database") {
		t.Fatalf("an unreachable bootstrap answered %v", err)
	} else if strings.Contains(err.Error(), "crm-secret") {
		t.Fatalf("the error prints the password: %v", err)
	}
}
