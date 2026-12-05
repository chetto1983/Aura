package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// CRMDatabase names the database Relaticle, the team CRM (docker/aura-crm), runs on, and the role that
// owns it, in Aura's own Postgres (measured on 18.7: verification
// 2026-12-05-crm-relaticle-serves-aura-identities.md, Task 1 Step 1).
const CRMDatabase = "aura_crm"

// EnsureCRMDatabase gives the CRM a database and a login role of the same name that owns it, over the
// bootstrap connection, as EnsureRoles gives Aura its roles. Relaticle's own migrations then run as that
// role at its start. Idempotent: the password is set on every run, so a new one takes effect at the next
// migrate. The caller holds the migration lock, so two runs cannot race CREATE DATABASE.
func EnsureCRMDatabase(ctx context.Context, bootstrapURL, name, password string) error {
	if bootstrapURL == "" || name == "" || password == "" {
		return errors.New("EnsureCRMDatabase: bootstrapURL, name and password must be non-empty")
	}
	pool, err := pgxpool.New(ctx, bootstrapURL)
	if err != nil {
		return fmt.Errorf("bootstrap pool %s: %w", redactDSN(bootstrapURL), err)
	}
	defer pool.Close()

	if err := ensureLoginRole(ctx, pool, name, password); err != nil {
		return err
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)`, name).Scan(&exists); err != nil {
		return fmt.Errorf("check database %s: %w", name, err)
	}
	if exists {
		return nil
	}
	if _, err := pool.Exec(ctx, "CREATE DATABASE "+quoteIdent(name)+" OWNER "+quoteIdent(name)); err != nil {
		return fmt.Errorf("create database %s: %w", name, err)
	}
	return nil
}
