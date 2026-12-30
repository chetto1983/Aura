package sidecardb

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/chetto1983/aura/internal/db"
)

// Ensure gives a sidecar its database and the login role that owns it, over the bootstrap connection,
// as db.EnsureRoles gives Aura its roles. The sidecar's own migrations then run as that role at its
// start. Idempotent: the password is set on every run, so a new one takes effect at the next migrate.
// A database that is already there keeps its owner. The caller holds the migration lock, so two runs
// cannot race CREATE ROLE or CREATE DATABASE.
func Ensure(ctx context.Context, bootstrapURL string, d Database, password string) error {
	if bootstrapURL == "" || d.Name == "" || password == "" {
		return errors.New("sidecardb.Ensure: bootstrapURL, database name and password must be non-empty")
	}
	pool, err := db.Open(ctx, &db.Config{URL: bootstrapURL})
	if err != nil {
		return fmt.Errorf("bootstrap pool: %w", err)
	}
	defer pool.Close()

	if err := db.EnsureLoginRole(ctx, pool, d.Name, password); err != nil {
		return err
	}
	var exists bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pg_database WHERE datname = $1)`, d.Name).Scan(&exists); err != nil {
		return fmt.Errorf("check database %s: %w", d.Name, err)
	}
	if exists {
		return nil
	}
	name := pgx.Identifier{d.Name}.Sanitize()
	if _, err := pool.Exec(ctx, "CREATE DATABASE "+name+" OWNER "+name); err != nil {
		return fmt.Errorf("create database %s: %w", d.Name, err)
	}
	return nil
}
