package crmdb

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// filledByItself are the unused tables Relaticle writes with nobody asking: rows in them are nobody's.
var filledByItself = []string{
	"agent_conversations", "ai_credit_balances", "ai_credit_transactions", "cache", "cache_locks", "failed_jobs",
	"job_batches", "jobs", "migrations", "notifications", "personal_access_tokens", "public_email_domains", "sessions",
	"settings",
}

// Check says whether the service would start on the database at url, and only reads. The updater asks
// it of the new image before it replaces Relaticle (deploy/aura-crm-cutover.sh). It returns how many
// rows go with each unused table that a person may have written in.
func Check(ctx context.Context, url string) (map[string]int64, error) {
	pool, err := Open(ctx, url)
	if err != nil {
		return nil, err
	}
	defer pool.Close()
	there, err := sqlc.New(pool).Tables(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the CRM database's tables: %w", err)
	}
	if slices.Contains(there, migrationsTable) {
		if dropped, err := unusedDropped(ctx, pool); err != nil || dropped {
			return nil, err
		}
	} else if !slices.Contains(there, "users") {
		return nil, nil
	}
	if err := CheckColumns(ctx, pool); err != nil {
		return nil, err
	}
	going := slices.DeleteFunc(unusedTables(), func(table string) bool { return !slices.Contains(there, table) })
	if err := checkNothingHolds(ctx, pool, going); err != nil {
		return nil, err
	}
	return countRows(ctx, pool, slices.DeleteFunc(going, func(table string) bool { return slices.Contains(filledByItself, table) }))
}

// checkNothingHolds finds what somebody else made on a table that goes, which stops the migration that
// drops it: a table that refers to it or inherits from it, or a view of it.
func checkNothingHolds(ctx context.Context, pool *pgxpool.Pool, going []string) error {
	rows, err := pool.Query(ctx, `
		WITH going AS (SELECT oid, relname FROM pg_class WHERE relname = ANY ($1) AND relkind IN ('r', 'p') AND pg_table_is_visible(oid)),
		held AS (
			SELECT conrelid AS holder, confrelid AS held FROM pg_constraint WHERE contype = 'f'
			UNION SELECT inhrelid, inhparent FROM pg_inherits
			UNION SELECT r.ev_class, d.refobjid FROM pg_depend d JOIN pg_rewrite r ON r.oid = d.objid
			       WHERE d.classid = 'pg_rewrite'::regclass AND d.refclassid = 'pg_class'::regclass)
		SELECT DISTINCT c.relname || ' holds ' || going.relname
		  FROM held JOIN going ON going.oid = held.held JOIN pg_class c ON c.oid = held.holder
		 WHERE held.holder NOT IN (SELECT oid FROM going) ORDER BY 1`, going)
	if err != nil {
		return fmt.Errorf("read what refers to the tables the CRM does not use: %w", err)
	}
	holders, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("read what refers to the tables the CRM does not use: %w", err)
	}
	if len(holders) > 0 {
		return errors.New("something the CRM did not make keeps a table that has to go: " + strings.Join(holders, "; "))
	}
	return nil
}
