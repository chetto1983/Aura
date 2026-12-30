//go:build db_integration

package crmdb_test

import (
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

func migrate(t *testing.T, address string) {
	t.Helper()
	if err := crmdb.Migrate(t.Context(), address); err != nil {
		t.Fatal(err)
	}
}

func TestOpenBoundsEveryQueryInTime(t *testing.T) {
	address := crmtest.EmptyDatabase(t)
	for asked, want := range map[string]string{address: "10s", address + "&statement_timeout=300": "300ms"} {
		pool, err := crmdb.Open(t.Context(), asked)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		var got string
		if err := pool.QueryRow(t.Context(), "SHOW statement_timeout").Scan(&got); err != nil || got != want {
			t.Errorf("a query may take %q, %v, want %q", got, err, want)
		}
	}
	const secret = "not-to-be-said"
	if _, err := crmdb.Open(t.Context(), "postgres://aura:"+secret+"@host:port/crm"); err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("a wrong address: %v", err)
	}
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func TestMigrateMakesTheRecordedTables(t *testing.T) {
	address := crmtest.EmptyDatabase(t)
	migrate(t, address)

	var want map[string]crmtest.Table
	if err := json.Unmarshal(crmtest.File(t, "structure.json"), &want); err != nil {
		t.Fatal(err)
	}
	got := crmtest.ReadStructure(t, crmtest.Open(t, address))
	for _, table := range slices.Sorted(maps.Keys(want)) {
		if !reflect.DeepEqual(got[table], want[table]) {
			t.Errorf("%s:\n got %+v\nwant %+v", table, got[table], want[table])
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d tables, want %d", len(got), len(want))
	}
}

// An installation has the tables and no aura_crm_migrations, because the service did not make it.
func TestMigrateLeavesAnInstallationAlone(t *testing.T) {
	address := crmtest.RecordedDatabase(t)
	pool := crmtest.Open(t, address)
	exec(t, pool, "DROP TABLE aura_crm_migrations")
	structure, rows := crmtest.ReadStructure(t, pool), crmtest.Rows(t, pool)
	for range 2 {
		migrate(t, address)
		if !reflect.DeepEqual(crmtest.ReadStructure(t, pool), structure) {
			t.Fatal("the migration changed the structure")
		}
		if !maps.Equal(crmtest.Rows(t, pool), rows) {
			t.Fatal("the migration changed the rows")
		}
	}
}

// A start cut short leaves its version marked dirty, which golang-migrate refuses for ever.
func TestMigrateGoesOnFromAStartCutShort(t *testing.T) {
	address := crmtest.EmptyDatabase(t)
	migrate(t, address)
	pool := crmtest.Open(t, address)
	exec(t, pool, "DROP TABLE media")
	exec(t, pool, "UPDATE aura_crm_migrations SET version = 1, dirty = true")
	migrate(t, address)
	if len(crmtest.ReadStructure(t, pool)["media"].Columns) == 0 {
		t.Fatal("the table the cut start had not made is still missing")
	}
}

func TestMigrateFromTwoStartsAtOnce(t *testing.T) {
	address := crmtest.EmptyDatabase(t)
	failures := make([]error, 4)
	var starts sync.WaitGroup
	for i := range failures {
		starts.Go(func() { failures[i] = crmdb.Migrate(t.Context(), address) })
	}
	starts.Wait()
	if err := errors.Join(failures...); err != nil {
		t.Fatal(err)
	}
	crmtest.ReadStructure(t, crmtest.Open(t, address))
}

func TestMigrateSaysWhatFailed(t *testing.T) {
	address := crmtest.EmptyDatabase(t)
	exec(t, crmtest.Open(t, address), "CREATE TABLE users (id char(26) PRIMARY KEY)")
	for range 2 {
		err := crmdb.Migrate(t.Context(), address)
		if err == nil || !strings.Contains(err.Error(), "mailcoach_subscriber_uuid") {
			t.Fatalf("Migrate = %v, want the column that is not there, at the second start too", err)
		}
		if strings.Contains(err.Error(), "CREATE TABLE") {
			t.Fatalf("the error holds the whole migration: %v", err)
		}
	}
}

// Going back to an older service must not run its migrations over a newer one's.
func TestMigrateRefusesANewerDatabase(t *testing.T) {
	address := crmtest.EmptyDatabase(t)
	migrate(t, address)
	pool := crmtest.Open(t, address)
	for _, dirty := range []string{"false", "true"} {
		exec(t, pool, "UPDATE aura_crm_migrations SET version = 9000, dirty = "+dirty)
		if err := crmdb.Migrate(t.Context(), address); err == nil {
			t.Errorf("a database at version 9000 (dirty: %s) was taken", dirty)
		}
		var version int
		if err := pool.QueryRow(t.Context(), "SELECT version FROM aura_crm_migrations").Scan(&version); err != nil || version != 9000 {
			t.Errorf("the version is now %d, %v", version, err)
		}
	}
}

func TestMigrateNeverShowsThePassword(t *testing.T) {
	address, err := url.Parse(crmtest.EmptyDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	password, _ := address.User.Password()
	addressOf := func(role, host, query string) string {
		changed := *address
		changed.User, changed.Host, changed.RawQuery = url.UserPassword(role, password), host, query
		return changed.String()
	}
	for name, wrong := range map[string]string{
		"a server that is not there":     addressOf("aura_migrate", "127.0.0.1:1", "sslmode=disable"),
		"a setting that does not exist":  addressOf("aura_migrate", address.Host, "sslmode=perhaps"),
		"a role that may make no table":  addressOf("aura_app", address.Host, "sslmode=disable"),
		"a role with another's password": addressOf("nobody_here", address.Host, "sslmode=disable"),
	} {
		if err := crmdb.Migrate(t.Context(), wrong); err == nil || strings.Contains(err.Error(), password) {
			t.Errorf("%s: %v, want an error without the password", name, err)
		}
	}
}

func TestCheckColumnsNamesWhatIsMissing(t *testing.T) {
	address := crmtest.EmptyDatabase(t)
	pool := crmtest.Open(t, address)
	if err := crmdb.CheckColumns(t.Context(), pool); err == nil || !strings.Contains(err.Error(), "users.id") {
		t.Fatalf("CheckColumns on an empty database = %v", err)
	}
	migrate(t, address)
	if err := crmdb.CheckColumns(t.Context(), pool); err != nil {
		t.Fatalf("CheckColumns on what the migration made: %v", err)
	}

	exec(t, pool, "ALTER TABLE people DROP COLUMN company_id")
	exec(t, pool, "ALTER TABLE tasks ALTER COLUMN title TYPE integer USING 0")
	err := crmdb.CheckColumns(t.Context(), pool)
	if err == nil {
		t.Fatal("CheckColumns accepts a column that is gone and one of another type")
	}
	for _, want := range []string{"people.company_id is missing", "tasks.title is integer, not character varying(255)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("CheckColumns = %v, want %q in it", err, want)
		}
	}
	if strings.Contains(err.Error(), "users.id") {
		t.Errorf("CheckColumns names a column that is right: %v", err)
	}

	pool.Close()
	if err := crmdb.CheckColumns(t.Context(), pool); err == nil {
		t.Error("CheckColumns answers without a database")
	}
}
