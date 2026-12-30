// Package crmdb is the CRM's database: the tables it runs on, which the migration here makes where
// an installation does not already have them, and the queries asked of them.
package crmdb

import (
	"context"
	"embed"
	"errors"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrationsTable is the service's own. An older installation also has a table `migrations`, which is
// not the service's list: migration 0002 drops it.
const migrationsTable = "aura_crm_migrations"

// Migrate makes the tables that are missing from the database at url, and drops those an older
// installation has that the service does not use: beforeMigrating is to come first. Every migration here must be one
// that can run again on what it has already done: see rerunCutShort.
func Migrate(ctx context.Context, url string) (err error) {
	// The pool's reading of the address: pgx's own would send Postgres the pool's settings, such as
	// pool_max_conns, as parameters it does not know.
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return fmt.Errorf("the CRM database's address: %w", err)
	}
	db := stdlib.OpenDB(*config.ConnConfig)
	defer func() { err = errors.Join(err, db.Close()) }()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("reach the CRM database: %w", err)
	}
	files, err := iofs.New(migrations, "migrations")
	if err != nil {
		return fmt.Errorf("read the CRM migrations: %w", err)
	}
	driver, err := postgres.WithInstance(db, &postgres.Config{MigrationsTable: migrationsTable})
	if err != nil {
		return fmt.Errorf("prepare the CRM migrations: %w", err)
	}
	migrator, err := migrate.NewWithInstance("iofs", files, "postgres", driver)
	if err != nil {
		return fmt.Errorf("prepare the CRM migrations: %w", err)
	}
	defer func() {
		_, closeErr := migrator.Close()
		err = errors.Join(err, closeErr)
	}()
	if err := rerunCutShort(migrator, files); err != nil {
		return fmt.Errorf("go back to the last whole CRM migration: %w", err)
	}
	if err := migrator.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate the CRM database: %w", inShort(err))
	}
	return nil
}

// rerunCutShort lets a migration that did not finish run again. golang-migrate marks it dirty
// before it starts and refuses every later start until someone clears the mark by hand, which on a
// customer's machine is nobody.
func rerunCutShort(migrator *migrate.Migrate, files source.Driver) error {
	version, dirty, err := migrator.Version()
	if errors.Is(err, migrate.ErrNilVersion) || err == nil && !dirty {
		return nil
	}
	if err != nil {
		return err
	}
	first, err := files.First()
	if err != nil {
		return err
	}
	if version == first {
		return migrator.Force(database.NilVersion)
	}
	// Not there when a newer service was cut short and this is the older one.
	previous, err := files.Prev(version)
	if err != nil {
		return err
	}
	return migrator.Force(int(previous))
}

// inShort leaves out the text of the whole migration, which golang-migrate puts in its error, and
// says what holds a table that could not be dropped, which Postgres keeps apart.
func inShort(err error) error {
	failed, ok := errors.AsType[database.Error](err)
	if !ok {
		return err
	}
	if refused, ok := errors.AsType[*pgconn.PgError](failed.OrigErr); ok && refused.Code == dependentObjects {
		return fmt.Errorf("%s: %w: %s", failed.Err, failed.OrigErr, refused.Detail)
	}
	return fmt.Errorf("%s: %w", failed.Err, failed.OrigErr)
}
