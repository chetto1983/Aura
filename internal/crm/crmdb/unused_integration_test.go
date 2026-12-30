//go:build db_integration

package crmdb_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

const (
	// An old installation's database before the service ever ran on it, and after it ran at version 1.
	neverMigrated = "DROP TABLE aura_crm_migrations"
	atVersionOne  = "UPDATE aura_crm_migrations SET version = 1"

	private = "nobody-is-to-read-this"
)

// installation is a database as an old installation has it, its unused tables included, some with rows.
func installation(t *testing.T, came string) (pool *pgxpool.Pool, address string) {
	t.Helper()
	address = crmtest.RecordedDatabase(t)
	pool = crmtest.Open(t, address)
	exec(t, pool, came)
	addUnused(t, pool)
	return pool, address
}

func addUnused(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	exec(t, pool, string(crmtest.File(t, "unused.sql")))
	exec(t, pool, "INSERT INTO cache VALUES ('"+private+"'), ('another')")
	exec(t, pool, "INSERT INTO favorites (id, workspace_id, user_id) SELECT 'f', id, user_id FROM workspaces LIMIT 1")
}

func start(t *testing.T, address string) {
	t.Helper()
	pool, err := crmdb.Ready(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()
}

// takeLog gives the lines the process has logged since, without their time.
func takeLog(t *testing.T) func() []map[string]any {
	t.Helper()
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return func() []map[string]any {
		var lines []map[string]any
		for line := range strings.Lines(log.String()) {
			var said map[string]any
			if err := json.Unmarshal([]byte(line), &said); err != nil {
				t.Fatal(err)
			}
			delete(said, "time")
			lines = append(lines, said)
		}
		return lines
	}
}

// besidesTheMigrations is relations without the service's own list, which a start writes.
func besidesTheMigrations(t *testing.T, pool *pgxpool.Pool) map[string]string {
	t.Helper()
	found := relations(t, pool)
	maps.DeleteFunc(found, func(name, _ string) bool { return strings.Contains(name, "aura_crm_migrations") })
	return found
}

func TestDropUnused(t *testing.T) {
	for name, came := range map[string]string{"never migrated": neverMigrated, "from version 1": atVersionOne} {
		t.Run(name, func(t *testing.T) {
			address := crmtest.RecordedDatabase(t)
			pool := crmtest.Open(t, address)
			exec(t, pool, came)
			exec(t, pool, "CREATE TABLE somebodys (id bigserial PRIMARY KEY, words text)")
			exec(t, pool, "INSERT INTO somebodys (words) VALUES ('"+private+"')")
			structure, kept := crmtest.ReadStructure(t, pool), besidesTheMigrations(t, pool)
			addUnused(t, pool)

			logged := takeLog(t)
			start(t, address)

			// Every table that stays, with its columns, indexes, counter and rows, and nothing else.
			if after := besidesTheMigrations(t, pool); !maps.Equal(after, kept) {
				t.Errorf("left:\n got %v\nwant %v", after, kept)
			}
			if !reflect.DeepEqual(crmtest.ReadStructure(t, pool), structure) {
				t.Error("a key, an index or a reference of a table that stays has changed")
			}
			want := []map[string]any{
				{"level": "INFO", "msg": "crm: about to drop the tables the CRM does not use", "tables": 66.0, "rows": map[string]any{"cache": 2.0, "favorites": 1.0}},
				{"level": "INFO", "msg": "crm: leaving the tables the CRM does not know", "tables": []any{"somebodys"}},
			}
			if got := logged(); !reflect.DeepEqual(got, want) {
				t.Errorf("logged:\n got %v\nwant %v", got, want)
			}
		})
	}
}

func TestDropUnusedTwice(t *testing.T) {
	pool, address := installation(t, neverMigrated)
	start(t, address)
	after, logged := relations(t, pool), takeLog(t)
	start(t, address)
	if again := relations(t, pool); !maps.Equal(again, after) {
		t.Errorf("the second start changed the database:\n got %v\nwant %v", again, after)
	}
	if got := logged(); got != nil {
		t.Errorf("the second start logged %v", got)
	}
}

// A table that takes one of the names once they are gone is somebody's: it stays, and no start says otherwise.
func TestDropUnusedIsDoneOnce(t *testing.T) {
	pool, address := installation(t, neverMigrated)
	start(t, address)
	exec(t, pool, "CREATE TABLE settings (id bigserial PRIMARY KEY)")
	logged := takeLog(t)
	start(t, address)
	if got := unusedIn(t, pool); !slices.Equal(got, []string{"settings"}) || logged() != nil {
		t.Errorf("a later start left %v and logged %v", got, logged())
	}
}

// A start killed while it dropped leaves its version marked, whether or not the statement had already
// taken the tables. Either way the next start finishes.
func TestDropUnusedAfterAStartCutShort(t *testing.T) {
	const marked = "UPDATE aura_crm_migrations SET version = 2, dirty = true"
	for name, gone := range map[string]bool{"the tables still there": false, "dirty at 2, tables already gone": true} {
		t.Run(name, func(t *testing.T) {
			address := crmtest.RecordedDatabase(t)
			pool := crmtest.Open(t, address)
			exec(t, pool, marked)
			if !gone {
				addUnused(t, pool)
			}
			rows := crmtest.Rows(t, pool)
			start(t, address)
			if left := unusedIn(t, pool); len(left) > 0 {
				t.Errorf("the next start left %v", left)
			}
			var dirty bool
			if err := pool.QueryRow(t.Context(), "SELECT dirty FROM aura_crm_migrations").Scan(&dirty); err != nil || dirty {
				t.Errorf("the version is still marked: %t, %v", dirty, err)
			}
			if !maps.Equal(crmtest.Rows(t, pool), rows) {
				t.Error("the rows that stay have changed")
			}
		})
	}
}

func TestDropUnusedFromFourStartsAtOnce(t *testing.T) {
	pool, address := installation(t, neverMigrated)
	rows := crmtest.Rows(t, pool)
	failures := make([]error, 4)
	var starts sync.WaitGroup
	for i := range failures {
		starts.Go(func() {
			ready, err := crmdb.Ready(t.Context(), address)
			if err == nil {
				ready.Close()
			}
			failures[i] = err
		})
	}
	starts.Wait()
	if err := errors.Join(failures...); err != nil {
		t.Fatal(err)
	}
	if left := unusedIn(t, pool); len(left) > 0 {
		t.Errorf("four starts left %v", left)
	}
	if !maps.Equal(crmtest.Rows(t, pool), rows) {
		t.Error("four starts changed the rows that stay")
	}
}

func TestDropUnusedOnANewDatabase(t *testing.T) {
	address := crmtest.EmptyDatabase(t)
	logged := takeLog(t)
	start(t, address)
	if got := logged(); got != nil {
		t.Errorf("a new installation logged %v", got)
	}
	want := append(slices.Clone(crmtest.Tables), "aura_crm_migrations")
	slices.Sort(want)
	if got := tablesIn(t, crmtest.Open(t, address)); !slices.Equal(got, want) {
		t.Errorf("a new installation has %v, want %v", got, want)
	}
}

// The check of the structure comes before the drop, whatever the service has already done there.
func TestNothingIsDroppedFromADatabaseThatIsRefused(t *testing.T) {
	for name, one := range map[string]struct{ came, change, missing string }{
		"a column gone, never migrated": {neverMigrated, "ALTER TABLE companies DROP COLUMN account_owner_id", "companies.account_owner_id is missing"},
		"a column gone, at version 1":   {atVersionOne, "ALTER TABLE companies DROP COLUMN account_owner_id", "companies.account_owner_id is missing"},
		"the people gone":               {neverMigrated, "ALTER TABLE users RENAME TO users_away", "users.id is missing"},
	} {
		t.Run(name, func(t *testing.T) {
			pool, address := installation(t, one.came)
			exec(t, pool, one.change)
			refusedUntouched(t, pool, address, one.missing)
		})
	}
	// Many programs have a table with one of these names. Here nothing is the CRM's.
	t.Run("another program's", func(t *testing.T) {
		address := crmtest.EmptyDatabase(t)
		pool := crmtest.Open(t, address)
		exec(t, pool, "CREATE TABLE sessions (id text)")
		refusedUntouched(t, pool, address, "companies.id is missing")
	})
}

func refusedUntouched(t *testing.T, pool *pgxpool.Pool, address, why string) {
	t.Helper()
	before := relations(t, pool)
	made, err := crmdb.Ready(t.Context(), address)
	if err == nil {
		made.Close()
		t.Fatal("the database was taken")
	}
	if !strings.Contains(err.Error(), why) {
		t.Errorf("Ready = %v, want %q in it", err, why)
	}
	if after := relations(t, pool); !maps.Equal(after, before) {
		t.Errorf("the refused database was changed:\n got %v\nwant %v", after, before)
	}
}

// Somebody's table that refers to one of these stops the drop of them all, and every start says which.
func TestDropUnusedStopsAtWhatSomebodyTiedToThem(t *testing.T) {
	pool, address := installation(t, neverMigrated)
	exec(t, pool, "CREATE TABLE somebodys (id bigint PRIMARY KEY, setting bigint CONSTRAINT somebodys_setting REFERENCES settings)")
	before := besidesTheMigrations(t, pool)
	for range 2 {
		made, err := crmdb.Ready(t.Context(), address)
		if err == nil {
			made.Close()
			t.Fatal("the drop took a table somebody refers to")
		}
		if !strings.Contains(err.Error(), "constraint somebodys_setting on table somebodys depends on table settings") {
			t.Errorf("Ready = %v, want what holds the table", err)
		}
		if after := besidesTheMigrations(t, pool); !maps.Equal(after, before) {
			t.Fatalf("the refused drop changed the database:\n got %v\nwant %v", after, before)
		}
	}
	exec(t, pool, "ALTER TABLE somebodys DROP CONSTRAINT somebodys_setting")
	start(t, address)
	if left := unusedIn(t, pool); len(left) > 0 {
		t.Errorf("without the reference, a start left %v", left)
	}
}

func tablesIn(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	var tables []string
	for name := range relations(t, pool) {
		if table, is := strings.CutPrefix(name, "r "); is {
			tables = append(tables, table)
		}
	}
	slices.Sort(tables)
	return tables
}

// unusedIn is what the database has beside the tables that stay and somebody's.
func unusedIn(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	return slices.DeleteFunc(tablesIn(t, pool), func(table string) bool {
		return table == "aura_crm_migrations" || table == "somebodys" || slices.Contains(crmtest.Tables, table)
	})
}
