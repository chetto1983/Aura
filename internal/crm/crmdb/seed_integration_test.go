//go:build db_integration

package crmdb_test

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm/crmdb"
	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// bornRows is what an installation just born holds: the owner, the workspace, 15 fields, 16 options.
const bornRows = 33

// born is every row of the 18 tables, every column as Postgres writes it, with each id replaced by
// what it is the id of and each moment by whether there is one.
func born(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	names := map[string]string{}
	name := func(sql string) {
		rows, err := pool.Query(t.Context(), sql)
		if err != nil {
			t.Fatal(err)
		}
		var id, is string
		if _, err := pgx.ForEachRow(rows, []any{&id, &is}, func() error { names[id] = is; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	name("SELECT id, 'the workspace ' || slug FROM workspaces")
	name("SELECT id, 'the user ' || email FROM users")
	name("SELECT id, 'the field ' || entity_type || '/' || code FROM custom_fields")
	name(`SELECT o.id, 'the option ' || f.entity_type || '/' || f.code || '/' || o.name
		FROM custom_field_options o JOIN custom_fields f ON f.id = o.custom_field_id`)

	var found []string
	for _, table := range crmtest.Tables {
		columns := crmtest.ReadColumns(t, pool, table)
		values := make([]string, len(columns))
		for i, column := range columns {
			values[i] = column.Name + "::text"
			if strings.HasPrefix(column.Type, "timestamp") {
				values[i] = "CASE WHEN " + column.Name + " IS NOT NULL THEN 'set' END"
			}
		}
		rows, err := pool.Query(t.Context(), "SELECT "+strings.Join(values, ", ")+" FROM "+table)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			row, err := rows.Values()
			if err != nil {
				t.Fatal(err)
			}
			said := table + ":"
			for i, value := range row {
				text, there := value.(string)
				if known, isID := names[text]; isID {
					text = known
				}
				// Nobody signs in as the owner: the recording has the owner's random password emptied.
				if there && (columns[i].Name != "password" || text != "") {
					said += " " + columns[i].Name + "=" + text
				}
			}
			found = append(found, said)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(found)
	return found
}

func migrated(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	address := crmtest.EmptyDatabase(t)
	migrate(t, address)
	return crmtest.Open(t, address), address
}

var bornAt = time.Date(2026, 12, 27, 10, 30, 0, 700e6, time.UTC)

func TestSeedWritesTheRecordedRows(t *testing.T) {
	// A test has one throwaway database, so each side is a test of its own.
	var want, got []string
	t.Run("recorded", func(t *testing.T) {
		pool, _ := migrated(t)
		exec(t, pool, string(crmtest.File(t, "new.sql")))
		want = born(t, pool)
	})
	t.Run("go", func(t *testing.T) {
		pool, _ := migrated(t)
		if err := crmdb.Seed(t.Context(), pool, bornAt); err != nil {
			t.Fatal(err)
		}
		got = born(t, pool)
		var moment string
		if err := pool.QueryRow(t.Context(), "SELECT max(created_at)::text FROM workspaces").Scan(&moment); err != nil || moment != "2026-12-27 10:30:00" {
			t.Errorf("made at %q, %v", moment, err)
		}
	})
	if len(want) != bornRows {
		t.Fatalf("the recorded installation just born has %d rows, not the %d this test was written on", len(want), bornRows)
	}
	for _, row := range want {
		if !slices.Contains(got, row) {
			t.Errorf("missing: %s", row)
		}
	}
	for _, row := range got {
		if !slices.Contains(want, row) {
			t.Errorf("not in the recording: %s", row)
		}
	}
}

// Every start of the service seeds, and on a database with a workspace that is nothing.
func TestSeedOnce(t *testing.T) {
	pool, address := migrated(t)
	failures := make([]error, 8)
	var starts sync.WaitGroup
	for i := range failures {
		starts.Go(func() { failures[i] = crmdb.Seed(t.Context(), pool, bornAt) })
	}
	starts.Wait()
	if err := errors.Join(failures...); err != nil {
		t.Fatal(err)
	}
	if rows := born(t, pool); len(rows) != bornRows {
		t.Fatalf("%d rows after eight seeds at once", len(rows))
	}
	before := crmtest.Rows(t, pool)
	ready, err := crmdb.Ready(t.Context(), address)
	if err != nil {
		t.Fatal(err)
	}
	ready.Close()
	if !maps.Equal(crmtest.Rows(t, pool), before) {
		t.Error("a second start changed the rows")
	}
}

func TestTwoStartsOnAnEmptyDatabaseMakeOneWorkspace(t *testing.T) {
	address := crmtest.EmptyDatabase(t)
	failures := make([]error, 2)
	var starts sync.WaitGroup
	for i := range failures {
		starts.Go(func() {
			pool, err := crmdb.Ready(t.Context(), address)
			if err == nil {
				pool.Close()
			}
			failures[i] = err
		})
	}
	starts.Wait()
	if err := errors.Join(failures...); err != nil {
		t.Fatal(err)
	}
	if rows := born(t, crmtest.Open(t, address)); len(rows) != bornRows {
		t.Fatalf("%d rows after two starts at once", len(rows))
	}
}

func TestSeedLeavesAnInstallationAlone(t *testing.T) {
	pool := crmtest.Open(t, crmtest.RecordedDatabase(t))
	before := crmtest.Rows(t, pool)
	if err := crmdb.Seed(t.Context(), pool, bornAt); err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(crmtest.Rows(t, pool), before) {
		t.Error("the seed wrote on an installation")
	}
}

// A seed cut in the middle leaves nothing, or the next start would take what it left for a workspace.
func TestSeedIsAllOrNothing(t *testing.T) {
	pool, _ := migrated(t)
	exec(t, pool, "ALTER TABLE custom_field_options ADD CONSTRAINT refused CHECK (name <> 'Chiusa persa')")
	if err := crmdb.Seed(t.Context(), pool, bornAt); err == nil {
		t.Fatal("a seed that could not write an option succeeded")
	}
	if rows := born(t, pool); len(rows) != 0 {
		t.Fatalf("it left %s", fmt.Sprint(rows))
	}
	exec(t, pool, "ALTER TABLE custom_field_options DROP CONSTRAINT refused")
	if err := crmdb.Seed(t.Context(), pool, bornAt); err != nil {
		t.Fatal(err)
	}
	if rows := born(t, pool); len(rows) != bornRows {
		t.Fatalf("the next start left %d rows", len(rows))
	}
}
