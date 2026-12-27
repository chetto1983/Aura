//go:build db_integration

// The live-Postgres tier of the installation's row: made by the migration, one id for good, and a
// switch that touches one module.
//
//	go test -tags db_integration -run 'TestInstallation' ./internal/modules/
package modules

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/dbtest/pgtest"
)

func TestInstallationRowSurvivesTheSwitch(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.MigratedPool(t)
	s := NewStore(pool)
	t.Cleanup(func() { _ = s.SetOff(ctx, CRM, false, "") })

	first, err := s.Installation(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if first.InstallationID == "" || first.CreatedAt.IsZero() || first.Licence != "" {
		t.Fatalf("the migration's row = %+v", first)
	}
	for _, off := range []bool{true, true, false} {
		if err := s.SetOff(ctx, CRM, off, "admin"); err != nil {
			t.Fatal(err)
		}
		row, err := s.Installation(ctx)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{}
		if off {
			want = []string{CRM}
		}
		if !slices.Equal(row.Off, want) {
			t.Fatalf("after SetOff(%v): off = %v, want %v", off, row.Off, want)
		}
		if row.InstallationID != first.InstallationID || !row.CreatedAt.Equal(first.CreatedAt) {
			t.Fatalf("the switch changed the installation: %+v, was %+v", row, first)
		}
	}
	t.Cleanup(func() { _ = s.SetLicence(ctx, "", "") })
	if err := s.SetLicence(ctx, "a licence", "admin"); err != nil {
		t.Fatal(err)
	}
	if row, err := s.Installation(ctx); err != nil || row.Licence != "a licence" || len(row.Off) != 0 {
		t.Fatalf("after SetLicence: %+v, %v", row, err)
	}
	if err := s.SetOff(ctx, "cmms", true, "admin"); !errors.Is(err, ErrUnknown) {
		t.Fatalf("SetOff of no module = %v, want ErrUnknown", err)
	}
}

// The switch writes one name into the stored list, so a module it does not know keeps its state:
// an older Aura never turns a newer module back on, and two switches at once do not overwrite.
func TestInstallationSwitchLeavesTheOtherModules(t *testing.T) {
	ctx := context.Background()
	pool := pgtest.MigratedPool(t)
	s := NewStore(pool)
	if _, err := pool.Exec(ctx, `UPDATE aura.installation SET modules_off = '{other}'`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `UPDATE aura.installation SET modules_off = '{}'`) })
	for _, off := range []bool{true, false} {
		if err := s.SetOff(ctx, CRM, off, ""); err != nil {
			t.Fatal(err)
		}
		row, err := s.Installation(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(row.Off, "other") || slices.Contains(row.Off, CRM) != off {
			t.Fatalf("after SetOff(crm, %v): off = %v", off, row.Off)
		}
	}
}
