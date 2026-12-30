//go:build db_integration

package sidecardb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/testenv"
)

// The database and role, made over the bootstrap connection.
func TestEnsure(t *testing.T) {
	ctx, bootstrap, super, d := throwaway(t)

	// The second run is the restart, and rotates the password; the quotes and spaces check the escaping.
	first, second := "first-"+d.Name, `it's a "new" one; \' `+d.Name
	for _, password := range []string{first, second} {
		if err := Ensure(ctx, bootstrap, d, password); err != nil {
			t.Fatalf("Ensure: %v", err)
		}
	}

	owner, err := db.Open(ctx, &db.Config{URL: sidecarDSN(t, bootstrap, d.Name, second)})
	if err != nil {
		t.Fatalf("the role cannot sign in with the latest password: %v", err)
	}
	defer owner.Close()
	if _, err := owner.Exec(ctx, "CREATE TABLE companies (id int)"); err != nil {
		t.Fatalf("the role cannot create in its database, as the sidecar's migrations do: %v", err)
	}
	if stale, err := db.Open(ctx, &db.Config{URL: sidecarDSN(t, bootstrap, d.Name, first)}); err == nil {
		stale.Close()
		t.Fatal("the first password still signs in after the second run")
	}

	err = Ensure(ctx, strings.Replace(bootstrap, "/postgres?", "/no_such_db?", 1), d, second)
	if err == nil || strings.Contains(err.Error(), second) {
		t.Fatalf("a failed run = %v; want an error that never shows the password", err)
	}
	var databases int
	if err := super.QueryRow(ctx, `SELECT count(*) FROM pg_database WHERE datname = $1`, d.Name).Scan(&databases); err != nil || databases != 1 {
		t.Fatalf("databases named %s = %d, %v", d.Name, databases, err)
	}
}

// The migrate step runs Ensure under the migration lock, so two of them at once both succeed.
func TestEnsureTwiceAtOnceUnderTheMigrationLock(t *testing.T) {
	ctx, bootstrap, _, d := throwaway(t)

	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			errs[i] = db.WithMigrationLock(ctx, bootstrap, func(ctx context.Context) error {
				return Ensure(ctx, bootstrap, d, "pw-"+d.Name)
			})
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}
}

// A database somebody else made keeps its owner: the migrate step does not take it over, and does
// not stop Aura's start for it.
func TestEnsureLeavesADatabaseWithAnotherOwner(t *testing.T) {
	ctx, bootstrap, super, d := throwaway(t)
	if _, err := super.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{d.Name}.Sanitize()); err != nil {
		t.Fatal(err)
	}

	if err := Ensure(ctx, bootstrap, d, "pw-"+d.Name); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	var owner string
	if err := super.QueryRow(ctx, `SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = $1`, d.Name).Scan(&owner); err != nil || owner != "aura" {
		t.Fatalf("owner = %q, %v; want the one it had", owner, err)
	}
}

// A bootstrap role that may make roles but not databases: the run fails and says which database.
func TestEnsureFailsWhenTheDatabaseCannotBeCreated(t *testing.T) {
	ctx, bootstrap, super, d := throwaway(t)
	maker := d.Name + "_maker"
	ident := pgx.Identifier{maker}.Sanitize()
	if _, err := super.Exec(ctx, "CREATE ROLE "+ident+" WITH LOGIN CREATEROLE PASSWORD 'maker'"); err != nil {
		t.Fatal(err)
	}
	// Before throwaway's own cleanup: the role the maker made goes, then the maker.
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = super.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{d.Name}.Sanitize())
		_, _ = super.Exec(ctx, "DROP ROLE IF EXISTS "+ident)
	})
	limited, err := url.Parse(bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	limited.User = url.UserPassword(maker, "maker")

	err = Ensure(ctx, limited.String(), d, "pw-secret")
	if err == nil || !strings.Contains(err.Error(), "create database "+d.Name) || strings.Contains(err.Error(), "pw-secret") {
		t.Fatalf("Ensure = %v", err)
	}
}

// throwaway names a database of the test's own, never a sidecar's real one: the cluster may hold a
// real aura_crm whose password this must not touch. It and its role are dropped at the end.
func throwaway(t *testing.T) (context.Context, string, *pgxpool.Pool, Database) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	host, port := os.Getenv("PGHOST"), os.Getenv("PGPORT")
	if host == "" {
		host = "127.0.0.1"
	}
	if port == "" {
		port = "5432"
	}
	bootstrap := fmt.Sprintf("postgres://aura:%s@%s:%s/postgres?sslmode=disable",
		testenv.Require(t, "POSTGRES_PASSWORD"), host, port)
	super, err := db.Open(ctx, &db.Config{URL: bootstrap})
	if err != nil {
		t.Fatalf("open bootstrap: %v", err)
	}
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	d := Database{Name: "aura_sidecar_test_" + hex.EncodeToString(suffix)}
	t.Cleanup(func() {
		ctx := context.Background()
		ident := pgx.Identifier{d.Name}.Sanitize()
		_, _ = super.Exec(ctx, "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)")
		_, _ = super.Exec(ctx, "DROP ROLE IF EXISTS "+ident)
		super.Close()
	})
	return ctx, bootstrap, super, d
}

func sidecarDSN(t *testing.T, bootstrap, name, password string) string {
	t.Helper()
	u, err := url.Parse(bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(name, password)
	u.Path = "/" + name
	return u.String()
}
