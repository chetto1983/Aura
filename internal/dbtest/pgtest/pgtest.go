//go:build db_integration

// Package pgtest is the harness of the db_integration tests that run on the migrated schema as the
// app role. It is a package of its own because internal/db's own tests import dbtest, and this one
// imports internal/db.
package pgtest

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/dbtest"
	"github.com/chetto1983/aura/internal/testenv"
)

// MigratedPool ensures the roles, migrates AURA_DB_MIGRATE_URL (never the live database, see
// dbtest.MigrateURL) and opens AURA_DB_URL as the app role, closed when the test ends.
func MigratedPool(t testing.TB) *pgxpool.Pool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pwd := testenv.Require(t, "POSTGRES_PASSWORD")
	migrateURL := dbtest.MigrateURL(t, testenv.Require(t, "AURA_DB_MIGRATE_URL"))
	appURL := testenv.Require(t, "AURA_DB_URL")
	host, port := os.Getenv("PGHOST"), os.Getenv("PGPORT")
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "5432"
	}
	if err := db.EnsureRoles(ctx, fmt.Sprintf("postgres://aura:%s@%s:%s/aura?sslmode=disable", pwd, host, port), pwd); err != nil {
		t.Fatalf("EnsureRoles: %v", err)
	}
	if _, err := db.Migrate(ctx, migrateURL); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	pool, err := db.Open(ctx, &db.Config{URL: appURL})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// SeedIdentity inserts a throwaway user identity named after label, deleted when the test ends with
// everything that cascades from it.
func SeedIdentity(t testing.TB, pool *pgxpool.Pool, label string) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user')`, id, label+"-test-"+id[:8]); err != nil {
		t.Fatalf("seed identity: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM aura.identities WHERE id = $1`, id) })
	return id
}
