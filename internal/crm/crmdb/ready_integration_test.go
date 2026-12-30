//go:build db_integration

package crmdb_test

import (
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// relations is every relation of the database with its columns, and the rows of each table.
func relations(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	rows, err := pool.Query(t.Context(), `
		SELECT c.relname, c.relkind::text, coalesce(string_agg(a.attname || ':' || format_type(a.atttypid, a.atttypmod), ',' ORDER BY a.attnum), '')
		  FROM pg_class c LEFT JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped
		 WHERE c.relnamespace = 'public'::regnamespace GROUP BY c.oid, c.relname, c.relkind`)
	if err != nil {
		t.Fatal(err)
	}
	found, tables := map[string]string{}, []string{}
	var name, kind, columns string
	if _, err := pgx.ForEachRow(rows, []any{&name, &kind, &columns}, func() error {
		found[kind+" "+name] = columns
		if kind == "r" {
			tables = append(tables, name)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		var sum string
		if err := pool.QueryRow(t.Context(), "SELECT count(*) || ' ' || coalesce(md5(string_agg(r.xmin || r::text, '|' ORDER BY r::text)), '') FROM "+
			pgx.Identifier{table}.Sanitize()+" r").Scan(&sum); err != nil {
			t.Fatal(err)
		}
		found["rows of "+table] = sum
	}
	return found
}

// An installation switched off with older tables has its tables and no aura_crm_migrations. It
// must be refused before the migration makes anything beside its old tables.
func TestReadyRefusesOlderTablesUntouched(t *testing.T) {
	address := crmtest.RecordedDatabase(t)
	pool := crmtest.Open(t, address)
	exec(t, pool, "DROP TABLE aura_crm_migrations")
	exec(t, pool, "DROP TABLE media")
	exec(t, pool, "ALTER TABLE companies DROP COLUMN account_owner_id")
	before := relations(t, pool)

	made, err := crmdb.Ready(t.Context(), address)
	if err == nil {
		made.Close()
		t.Fatal("a database with a column missing was taken")
	}
	if !strings.Contains(err.Error(), "companies.account_owner_id is missing") {
		t.Errorf("Ready = %v, want the column named", err)
	}
	if after := relations(t, pool); !maps.Equal(after, before) {
		t.Errorf("the refused database was changed:\n got %v\nwant %v", after, before)
	}
}

// A table that is gone altogether, on a database the service never migrated, is not one to make anew:
// the records would be there and what was in the table would not.
func TestReadyRefusesADatabaseWithAWholeTableGone(t *testing.T) {
	address := crmtest.RecordedDatabase(t)
	pool := crmtest.Open(t, address)
	exec(t, pool, "DROP TABLE aura_crm_migrations")
	exec(t, pool, "ALTER TABLE custom_fields RENAME TO custom_fields_away")
	before := relations(t, pool)

	made, err := crmdb.Ready(t.Context(), address)
	if err == nil {
		made.Close()
		t.Fatal("a database with a table missing was taken")
	}
	if !strings.Contains(err.Error(), "custom_fields.id is missing") {
		t.Errorf("Ready = %v, want the table named", err)
	}
	if after := relations(t, pool); !maps.Equal(after, before) {
		t.Errorf("the refused database was changed:\n got %v\nwant %v", after, before)
	}
}

// What the cutover finds: every table as the old installation left it, and no migration of the service's yet.
func TestReadyTakesAnOldInstallationAsItIs(t *testing.T) {
	address := crmtest.RecordedDatabase(t)
	pool := crmtest.Open(t, address)
	exec(t, pool, "DROP TABLE aura_crm_migrations")

	ready, err := crmdb.Ready(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	ready.Close()
}

// The address may size the pool, and the migration reads the same address: Postgres knows no such
// parameter and refuses a connection that sends it.
func TestReadyWithAPoolSizeInTheAddress(t *testing.T) {
	address, err := url.Parse(crmtest.RecordedDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	query := address.Query()
	query.Set("pool_max_conns", "3")
	address.RawQuery = query.Encode()

	pool, err := crmdb.Ready(t.Context(), address.String())
	if err != nil {
		t.Fatalf("Ready = %v", err)
	}
	defer pool.Close()
	if got := pool.Config().MaxConns; got != 3 {
		t.Errorf("the pool holds %d connections, want the 3 of its address", got)
	}
}

// The first thing asked of the database is now its columns, and a refusal there goes to the log.
func TestReadyNeverShowsThePassword(t *testing.T) {
	address, err := url.Parse(crmtest.EmptyDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	const secret = "not-to-be-said"
	for name, wrong := range map[string]url.URL{
		"a server that is not there": {Scheme: "postgres", User: url.UserPassword("aura_migrate", secret), Host: "127.0.0.1:1", Path: address.Path},
		"another's password":         {Scheme: "postgres", User: url.UserPassword("aura_migrate", secret), Host: address.Host, Path: address.Path, RawQuery: "sslmode=disable"},
	} {
		if pool, err := crmdb.Ready(t.Context(), wrong.String()); err == nil {
			pool.Close()
			t.Errorf("%s was taken", name)
		} else if strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the error shows the password", name)
		}
	}
}
