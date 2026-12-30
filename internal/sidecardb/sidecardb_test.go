package sidecardb

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// The CRM's names are what an installation already holds: its database and role, the key in .env, and
// the names of the dumps already in the backup directory.
func TestAllHoldsTheCRMUnderItsOwnNames(t *testing.T) {
	want := []Database{{Name: "aura_crm", PasswordEnv: "AURA_CRM_DB_PASSWORD", BackupPrefix: "aura_crm"}}
	if got := All(); !slices.Equal(got, want) {
		t.Fatalf("All() = %+v, want %+v", got, want)
	}
}

func TestPasswordIsReadFromTheDatabasesOwnVariable(t *testing.T) {
	d := Database{Name: "x", PasswordEnv: "AURA_TEST_SIDECAR_PASSWORD"}
	t.Setenv(d.PasswordEnv, ` it's "quoted" `)
	if got := d.Password(); got != ` it's "quoted" ` {
		t.Fatalf("Password() = %q", got)
	}
	t.Setenv(d.PasswordEnv, "")
	if got := d.Password(); got != "" {
		t.Fatalf("an empty variable = %q", got)
	}
}

// A sidecar's database is refused before any connection when an input is missing, and a bootstrap URL
// that cannot be parsed fails without echoing the password it carries.
func TestEnsureRefusesBeforeConnecting(t *testing.T) {
	ctx := context.Background()
	const valid = "postgres://aura:pw@127.0.0.1:1/postgres?sslmode=disable"
	crm := All()[0]
	for _, c := range []struct{ url, name, password string }{
		{"", crm.Name, "crm-secret"},
		{valid, "", "crm-secret"},
		{valid, crm.Name, ""},
	} {
		if err := Ensure(ctx, c.url, Database{Name: c.name}, c.password); err == nil || !strings.Contains(err.Error(), "must be non-empty") {
			t.Errorf("Ensure(%q, %q, %q) = %v, want the missing input named", c.url, c.name, c.password, err)
		}
	}

	err := Ensure(ctx, "postgres://aura:bootstrap-secret@127.0.0.1:notaport/postgres", crm, "crm-secret")
	if err == nil || !strings.Contains(err.Error(), "bootstrap pool") {
		t.Fatalf("an unparsable bootstrap URL answered %v", err)
	}
	if strings.Contains(err.Error(), "bootstrap-secret") || strings.Contains(err.Error(), "crm-secret") {
		t.Fatalf("the error shows a password: %v", err)
	}
}
