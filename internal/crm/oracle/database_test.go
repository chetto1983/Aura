//go:build crm_oracle

package oracle

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/crm/crmtest"
)

// tables is the order rows.sql loads in: each table after those it refers to. checkRowsLoad proves it.
var tables = crmtest.Tables

type database = crmtest.DB

// readRows writes the 18 tables as INSERT statements: no psql command and no session setting, both of
// which pg_dump 18 puts in a plain dump, so pool.Exec(ctx, file) loads it. The sequences follow, or
// the first row written after loading would collide with a loaded one. The last id comes first: a list
// that forgets to put equal records in the order of their ids shows it. The history has it the other way
// round, the last id first among equals, and an index on its moments: read backwards, the index gives
// back the rows of one moment from the last written to the first. So its rows are in no order at all.
func readRows(t *testing.T, db database) string {
	t.Helper()
	var file, sequences strings.Builder
	for _, table := range tables {
		order := "id DESC"
		if table == "activity_log" {
			order = "md5(id::text)"
		}
		columns := crmtest.ReadColumns(t, db, table)
		names, values := make([]string, 0, len(columns)), make([]string, 0, len(columns))
		for _, column := range columns {
			names = append(names, column.Name)
			values = append(values, "quote_nullable("+column.Name+"::text)")
			if column.Default != nil && strings.HasPrefix(*column.Default, "nextval(") {
				last := one[int64](t, db, "SELECT coalesce(max("+column.Name+"), 0) FROM "+table)
				fmt.Fprintf(&sequences, "SELECT setval(pg_get_serial_sequence('%s', '%s'), %d, %t);\n", table, column.Name, max(last, 1), last > 0)
			}
		}
		rows := scalars[string](t, db, "SELECT '(' || concat_ws(', ', "+strings.Join(values, ", ")+") || ')' FROM "+table+" ORDER BY "+order)
		if len(rows) > 0 {
			fmt.Fprintf(&file, "INSERT INTO %s (%s) VALUES\n%s;\n\n", table, strings.Join(names, ", "), strings.Join(rows, ",\n"))
		}
	}
	return file.String() + sequences.String()
}

// checkRowsLoad empties the 18 tables, loads the file as a test will, reads the tables back and puts
// everything as it was.
func checkRowsLoad(t *testing.T, conn *pgx.Conn, rows string) {
	t.Helper()
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	exec(t, tx, "TRUNCATE "+strings.Join(tables, ", ")+" CASCADE")
	exec(t, tx, rows)
	if loaded := readRows(t, tx); loaded != rows {
		t.Fatal("rows.sql, loaded, does not give the rows it was written from")
	}
}

func exec(t *testing.T, db database, sql string, args ...any) int64 {
	t.Helper()
	tag, err := db.Exec(t.Context(), sql, args...)
	if err != nil {
		t.Fatalf("%.200s: %v", sql, err)
	}
	return tag.RowsAffected()
}

func scalars[T any](t *testing.T, db database, sql string, args ...any) []T {
	t.Helper()
	return collect(t, db, pgx.RowTo[T], sql, args...)
}

func one[T any](t *testing.T, db database, sql string, args ...any) T {
	t.Helper()
	found := scalars[T](t, db, sql, args...)
	if len(found) != 1 {
		t.Fatalf("%.200s: %d rows, want one", sql, len(found))
	}
	return found[0]
}

func collect[T any](t *testing.T, db database, read pgx.RowToFunc[T], sql string, args ...any) []T {
	t.Helper()
	rows, err := db.Query(t.Context(), sql, args...)
	if err != nil {
		t.Fatalf("%.200s: %v", sql, err)
	}
	found, err := pgx.CollectRows(rows, read)
	if err != nil {
		t.Fatalf("%.200s: %v", sql, err)
	}
	return found
}
