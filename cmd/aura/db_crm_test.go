package main

import (
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/sidecardb"
)

// The CRM's database needs the bootstrap connection. Without a CRM password nothing is tried; with one
// but no bootstrap credentials, migrate goes on and says why the CRM has no database; with both, a
// connection that fails fails the migrate.
func TestEnsureSidecarDatabasesNeedsThePasswordAndTheBootstrapConnection(t *testing.T) {
	unreachable := "postgres://aura:pw@127.0.0.1:1/aura?sslmode=disable&connect_timeout=2"
	cfg := &config.Config{DB: db.Config{BootstrapURL: unreachable}}
	t.Setenv("AURA_CRM_DB_PASSWORD", "")
	if err := ensureSidecarDatabases(t.Context(), cfg, true, sidecardb.All()); err != nil {
		t.Fatalf("no CRM password: %v", err)
	}

	t.Setenv("AURA_CRM_DB_PASSWORD", "crm-secret")
	var err error
	warning := captureStderr(t, func() { err = ensureSidecarDatabases(t.Context(), cfg, false, sidecardb.All()) })
	if err != nil || !strings.Contains(warning, "the database aura_crm was not ensured") {
		t.Fatalf("no bootstrap: err %v, warning %q", err, warning)
	}
	if strings.Contains(warning, "crm-secret") {
		t.Fatalf("the warning prints the password: %q", warning)
	}

	if err := ensureSidecarDatabases(t.Context(), cfg, true, sidecardb.All()); err == nil || !strings.Contains(err.Error(), "ensure database aura_crm") {
		t.Fatalf("an unreachable bootstrap answered %v", err)
	} else if strings.Contains(err.Error(), "crm-secret") {
		t.Fatalf("the error prints the password: %v", err)
	}
}

// No sidecar, nothing to do: not even the bootstrap connection is opened.
func TestEnsureSidecarDatabasesWithAnEmptyList(t *testing.T) {
	cfg := &config.Config{DB: db.Config{BootstrapURL: "not a url"}}
	if err := ensureSidecarDatabases(t.Context(), cfg, true, nil); err != nil {
		t.Fatal(err)
	}
}
