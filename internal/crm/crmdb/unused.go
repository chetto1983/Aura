package crmdb

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// What Postgres answers of a table that is not there, and of one that something else refers to.
const (
	undefinedTable   = "42P01"
	dependentObjects = "2BP01"
)

//go:embed migrations/0002_drop_unused.up.sql
var dropUnused string

// dropUnusedVersion is that migration's number.
const dropUnusedVersion = 2

// unusedTables are the tables of an older installation that the service does not use, read from the migration
// that drops them: what is checked and counted is what goes.
func unusedTables() []string {
	_, names, _ := strings.Cut(dropUnused, "DROP TABLE IF EXISTS")
	names, _, _ = strings.Cut(names, ";")
	return strings.Fields(strings.ReplaceAll(names, ",", " "))
}

// unusedDropped says whether that migration has run whole. A table with one of the names is then
// somebody's, made since.
func unusedDropped(ctx context.Context, pool *pgxpool.Pool) (dropped bool, err error) {
	err = pool.QueryRow(ctx, "SELECT EXISTS (SELECT FROM "+migrationsTable+" WHERE version >= $1 AND NOT dirty)", dropUnusedVersion).Scan(&dropped)
	if err != nil {
		return false, fmt.Errorf("read how far the CRM database was migrated: %w", err)
	}
	return dropped, nil
}

// keptTables are those the service made or uses. No query reads custom_field_sections, but
// custom_fields has a column for it.
func keptTables() []string {
	kept := []string{migrationsTable, "custom_field_sections"}
	for _, used := range usedColumns {
		kept = append(kept, used.table)
	}
	return kept
}

// logUnused says what is about to go, and what stays though nobody here knows it. Names and counts
// only: the rows may be a person's.
func logUnused(ctx context.Context, pool *pgxpool.Pool, going, there []string) error {
	rows, err := countRows(ctx, pool, going)
	if tableGone(err) {
		return nil // Another start has just dropped them, all together, and has logged it.
	}
	if err != nil {
		return err
	}
	slog.Info("crm: about to drop the tables the CRM does not use", "tables", len(going), "rows", rows)
	kept := keptTables()
	unknown := slices.DeleteFunc(slices.Clone(there), func(table string) bool {
		return slices.Contains(going, table) || slices.Contains(kept, table)
	})
	if len(unknown) > 0 {
		slog.Info("crm: leaving the tables the CRM does not know", "tables", unknown)
	}
	return nil
}

// countRows counts the rows of each table that has any.
func countRows(ctx context.Context, pool *pgxpool.Pool, tables []string) (map[string]int64, error) {
	counts := map[string]int64{}
	for _, table := range tables {
		var count int64
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&count); err != nil {
			return nil, fmt.Errorf("count the rows of %s: %w", table, err)
		}
		if count > 0 {
			counts[table] = count
		}
	}
	return counts, nil
}

func tableGone(err error) bool {
	refused, ok := errors.AsType[*pgconn.PgError](err)
	return ok && refused.Code == undefinedTable
}
