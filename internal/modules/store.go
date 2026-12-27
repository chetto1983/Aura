package modules

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db/sqlc"
)

var errNoRow = errors.New("modules: the installation has no row")

// Store is aura.installation in Postgres.
type Store struct{ q *sqlc.Queries }

// NewStore builds the store over pool.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{q: sqlc.New(pool)} }

// Installation reads the installation's row, which the migration created.
func (s *Store) Installation(ctx context.Context) (Row, error) {
	row, err := s.q.GetInstallation(ctx)
	if err != nil {
		return Row{}, fmt.Errorf("modules: read the installation: %w", err)
	}
	return Row{
		InstallationID: row.ID.String(),
		CreatedAt:      row.CreatedAt.Time,
		Licence:        row.Licence,
		Off:            row.ModulesOff,
	}, nil
}

// SetLicence replaces the licence, which the gate has accepted.
func (s *Store) SetLicence(ctx context.Context, text, by string) error {
	changed, err := s.q.SetInstallationLicence(ctx, sqlc.SetInstallationLicenceParams{
		Licence: text, UpdatedBy: pgtype.Text{String: by, Valid: by != ""},
	})
	if err != nil {
		return fmt.Errorf("modules: store the licence: %w", err)
	}
	if changed != 1 {
		return errNoRow
	}
	return nil
}

// SetOff turns one module off or on. It is one UPDATE of that one name, so two administrators
// switching two modules at once both succeed.
func (s *Store) SetOff(ctx context.Context, name string, off bool, by string) error {
	if _, ok := ByName(name); !ok {
		return ErrUnknown
	}
	changed, err := s.q.SetModuleOff(ctx, sqlc.SetModuleOffParams{
		Name: name, IsOff: off, UpdatedBy: pgtype.Text{String: by, Valid: by != ""},
	})
	if err != nil {
		return fmt.Errorf("modules: switch %s: %w", name, err)
	}
	if changed != 1 {
		return errNoRow
	}
	return nil
}
