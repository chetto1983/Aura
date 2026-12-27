//go:build crm_oracle

package oracle

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// tables are the 18 of Relaticle's 85 that Aura's use of the CRM touches, each after the tables it
// refers to: rows.sql loads in this order. checkRowsLoad proves it.
var tables = []string{
	"users", "workspaces", "workspace_user", "aura_identities",
	"custom_field_sections", "custom_fields", "custom_field_options",
	"companies", "people", "opportunities", "tasks", "notes",
	"noteables", "taskables", "task_user", "custom_field_values", "activity_log", "media",
}

type database interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

type tableStructure struct {
	Columns     []columnStructure     `json:"columns"`
	PrimaryKey  []string              `json:"primary_key"`
	Unique      []uniqueStructure     `json:"unique"`
	Indexes     []definitionStructure `json:"indexes"`
	ForeignKeys []definitionStructure `json:"foreign_keys"`
}

type columnStructure struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Nullable bool    `json:"nullable"`
	Default  *string `json:"default"`
}

type uniqueStructure struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
}

type definitionStructure struct {
	Name       string `json:"name"`
	Definition string `json:"definition"`
}

func readStructure(t *testing.T, db database) map[string]tableStructure {
	t.Helper()
	structure := make(map[string]tableStructure, len(tables))
	for _, table := range tables {
		keys := keysOf(t, db, table, "p")
		if len(keys) != 1 {
			t.Fatalf("%s has %d primary keys", table, len(keys))
		}
		structure[table] = tableStructure{
			PrimaryKey: keys[0].Columns,
			Columns:    columnsOf(t, db, table),
			Unique:     keysOf(t, db, table, "u"),
			Indexes: query[definitionStructure](t, db, `
				SELECT i.relname, pg_get_indexdef(i.oid)
				  FROM pg_index x JOIN pg_class i ON i.oid = x.indexrelid
				 WHERE x.indrelid = $1::regclass AND NOT EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conindid = i.oid AND c.contype IN ('p', 'u'))
				 ORDER BY i.relname`, table),
			ForeignKeys: query[definitionStructure](t, db, `
				SELECT c.conname, pg_get_constraintdef(c.oid)
				  FROM pg_constraint c JOIN pg_class target ON target.oid = c.confrelid
				 WHERE c.conrelid = $1::regclass AND c.contype = 'f' AND target.relname = ANY ($2) ORDER BY c.conname`, table, tables),
		}
	}
	return structure
}

func columnsOf(t *testing.T, db database, table string) []columnStructure {
	t.Helper()
	return query[columnStructure](t, db, `
		SELECT a.attname, format_type(a.atttypid, a.atttypmod), NOT a.attnotnull, pg_get_expr(d.adbin, d.adrelid)
		  FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
		 WHERE a.attrelid = $1::regclass AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`, table)
}

// keysOf reads the primary key ("p") or the unique rules ("u") of a table.
func keysOf(t *testing.T, db database, table, kind string) []uniqueStructure {
	t.Helper()
	return query[uniqueStructure](t, db, `
		SELECT c.conname, ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(num, place)
		                          JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.num ORDER BY k.place)
		  FROM pg_constraint c WHERE c.conrelid = $1::regclass AND c.contype = $2::"char" ORDER BY c.conname`, table, kind)
}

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
		columns := columnsOf(t, db, table)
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

func query[T any](t *testing.T, db database, sql string, args ...any) []T {
	t.Helper()
	return collect(t, db, pgx.RowToStructByPos[T], sql, args...)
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
