//go:build db_integration || crm_oracle

package crmtest

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Tables are the 18 of Relaticle's 85 that Aura's use of the CRM touches, each after the tables it
// refers to.
var Tables = []string{
	"users", "workspaces", "workspace_user", "aura_identities",
	"custom_field_sections", "custom_fields", "custom_field_options",
	"companies", "people", "opportunities", "tasks", "notes",
	"noteables", "taskables", "task_user", "custom_field_values", "activity_log", "media",
}

// DB is a connection, a pool or a transaction.
type DB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Table is the shape of one table, as structure.json keeps it.
type Table struct {
	Columns     []Column     `json:"columns"`
	PrimaryKey  []string     `json:"primary_key"`
	Unique      []Unique     `json:"unique"`
	Indexes     []Definition `json:"indexes"`
	ForeignKeys []Definition `json:"foreign_keys"`
}

// Column is one column, its type as Postgres writes it.
type Column struct {
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Nullable bool    `json:"nullable"`
	Default  *string `json:"default"`
}

// Unique is a rule that no two rows share these columns.
type Unique struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
}

// Definition is an index or a foreign key in Postgres's own words.
type Definition struct {
	Name       string `json:"name"`
	Definition string `json:"definition"`
}

// ReadStructure reads the shape of the 18 tables.
func ReadStructure(t testing.TB, db DB) map[string]Table {
	t.Helper()
	structure := make(map[string]Table, len(Tables))
	for _, table := range Tables {
		keys := keysOf(t, db, table, "p")
		if len(keys) != 1 {
			t.Fatalf("%s has %d primary keys", table, len(keys))
		}
		structure[table] = Table{
			PrimaryKey: keys[0].Columns,
			Columns:    ReadColumns(t, db, table),
			Unique:     keysOf(t, db, table, "u"),
			Indexes: query[Definition](t, db, `
				SELECT i.relname, pg_get_indexdef(i.oid)
				  FROM pg_index x JOIN pg_class i ON i.oid = x.indexrelid
				 WHERE x.indrelid = $1::regclass AND NOT EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conindid = i.oid AND c.contype IN ('p', 'u'))
				 ORDER BY i.relname`, table),
			ForeignKeys: query[Definition](t, db, `
				SELECT c.conname, pg_get_constraintdef(c.oid)
				  FROM pg_constraint c JOIN pg_class target ON target.oid = c.confrelid
				 WHERE c.conrelid = $1::regclass AND c.contype = 'f' AND target.relname = ANY ($2) ORDER BY c.conname`, table, Tables),
		}
	}
	return structure
}

// ReadColumns reads the columns of one table, in their order.
func ReadColumns(t testing.TB, db DB, table string) []Column {
	t.Helper()
	return query[Column](t, db, `
		SELECT a.attname, format_type(a.atttypid, a.atttypmod), NOT a.attnotnull, pg_get_expr(d.adbin, d.adrelid)
		  FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
		 WHERE a.attrelid = $1::regclass AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`, table)
}

// keysOf reads the primary key ("p") or the unique rules ("u") of a table.
func keysOf(t testing.TB, db DB, table, kind string) []Unique {
	t.Helper()
	return query[Unique](t, db, `
		SELECT c.conname, ARRAY(SELECT a.attname::text FROM unnest(c.conkey) WITH ORDINALITY k(num, place)
		                          JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.num ORDER BY k.place)
		  FROM pg_constraint c WHERE c.conrelid = $1::regclass AND c.contype = $2::"char" ORDER BY c.conname`, table, kind)
}

func query[T any](t testing.TB, db DB, sql string, args ...any) []T {
	t.Helper()
	rows, err := db.Query(t.Context(), sql, args...)
	if err != nil {
		t.Fatalf("%.200s: %v", sql, err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if err != nil {
		t.Fatalf("%.200s: %v", sql, err)
	}
	return found
}
