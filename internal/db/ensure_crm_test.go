package db

import (
	"context"
	"strings"
	"testing"
)

// The CRM's database is refused before any connection when an input is missing, and a bootstrap URL
// that cannot be parsed fails without echoing the password it carries.
func TestEnsureCRMDatabaseRefusesBeforeConnecting(t *testing.T) {
	ctx := context.Background()
	const valid = "postgres://aura:pw@127.0.0.1:1/postgres?sslmode=disable"
	for _, c := range []struct{ url, name, password string }{
		{"", CRMDatabase, "crm-secret"},
		{valid, "", "crm-secret"},
		{valid, CRMDatabase, ""},
	} {
		if err := EnsureCRMDatabase(ctx, c.url, c.name, c.password); err == nil || !strings.Contains(err.Error(), "must be non-empty") {
			t.Errorf("EnsureCRMDatabase(%q, %q, %q) = %v, want the missing input named", c.url, c.name, c.password, err)
		}
	}

	err := EnsureCRMDatabase(ctx, "postgres://aura:bootstrap-secret@127.0.0.1:notaport/postgres", CRMDatabase, "crm-secret")
	if err == nil || !strings.Contains(err.Error(), "bootstrap pool") {
		t.Fatalf("an unparsable bootstrap URL answered %v", err)
	}
	if strings.Contains(err.Error(), "bootstrap-secret") || strings.Contains(err.Error(), "crm-secret") {
		t.Fatalf("the error shows a password: %v", err)
	}
}
