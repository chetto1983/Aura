//go:build db_integration

package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/sidecardb"
	"github.com/chetto1983/aura/internal/testenv"
)

// The migrate step creates the database of every entry in the list whose password is set.
func TestEverySidecarDatabaseIsCreated(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	bootstrap := migrationTestDSN("aura", testenv.Require(t, "POSTGRES_PASSWORD"),
		envDefaultForTest("PGHOST", "127.0.0.1"), envDefaultForTest("PGPORT", "5432"), "postgres")
	super, err := db.Open(ctx, &db.Config{URL: bootstrap})
	if err != nil {
		t.Fatalf("open bootstrap: %v", err)
	}
	t.Cleanup(super.Close)

	stamp := time.Now().UnixNano()
	var sidecars []sidecardb.Database
	for i := range 2 {
		name := fmt.Sprintf("aura_sidecar_cli_%d_%d", i, stamp)
		env := fmt.Sprintf("AURA_TEST_SIDECAR_%d_PASSWORD", i)
		t.Setenv(env, "pw-"+name)
		sidecars = append(sidecars, sidecardb.Database{Name: name, PasswordEnv: env, BackupPrefix: name})
		t.Cleanup(func() {
			_, _ = super.Exec(context.Background(), `DROP DATABASE IF EXISTS `+quoteTestIdentifier(name)+` WITH (FORCE)`)
			_, _ = super.Exec(context.Background(), `DROP ROLE IF EXISTS `+quoteTestIdentifier(name))
		})
	}

	cfg := &config.Config{DB: db.Config{BootstrapURL: bootstrap}}
	if err := ensureSidecarDatabases(ctx, cfg, true, sidecars); err != nil {
		t.Fatalf("ensureSidecarDatabases: %v", err)
	}
	for _, d := range sidecars {
		var owner string
		if err := super.QueryRow(ctx, `SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = $1`, d.Name).Scan(&owner); err != nil || owner != d.Name {
			t.Fatalf("database %s: owner %q, %v", d.Name, owner, err)
		}
	}
}
