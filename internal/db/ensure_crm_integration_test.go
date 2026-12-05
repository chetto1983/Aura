//go:build db_integration

package db

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The CRM's database and role, made over the bootstrap connection. The name is the test's own, never
// CRMDatabase: the cluster may hold a real aura_crm whose password this must not touch.
func TestEnsureCRMDatabase(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	suffix := make([]byte, 4)
	_, _ = rand.Read(suffix)
	name := "aura_crm_test_" + hex.EncodeToString(suffix)
	bootstrap := roleDSN(t, "aura", "postgres")

	super, err := Open(ctx, &Config{URL: bootstrap})
	if err != nil {
		t.Fatalf("open bootstrap: %v", err)
	}
	defer super.Close()
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = super.Exec(ctx, "DROP DATABASE IF EXISTS "+quoteIdent(name)+" WITH (FORCE)")
		_, _ = super.Exec(ctx, "DROP ROLE IF EXISTS "+quoteIdent(name))
	})

	// The second run is the restart, and rotates the password; the quote checks the escaping.
	first, second := "first-"+name, `it's-`+name
	for _, password := range []string{first, second} {
		if err := EnsureCRMDatabase(ctx, bootstrap, name, password); err != nil {
			t.Fatalf("EnsureCRMDatabase: %v", err)
		}
	}

	owner, err := Open(ctx, &Config{URL: crmDSN(t, bootstrap, name, second)})
	if err != nil {
		t.Fatalf("the role cannot sign in with the latest password: %v", err)
	}
	defer owner.Close()
	if _, err := owner.Exec(ctx, "CREATE TABLE companies (id int)"); err != nil {
		t.Fatalf("the role cannot create in its database, as Relaticle's migrations do: %v", err)
	}
	if stale, err := Open(ctx, &Config{URL: crmDSN(t, bootstrap, name, first)}); err == nil {
		stale.Close()
		t.Fatal("the first password still signs in after the second run")
	}

	err = EnsureCRMDatabase(ctx, strings.Replace(bootstrap, "/postgres?", "/no_such_db?", 1), name, second)
	if err == nil || strings.Contains(err.Error(), second) {
		t.Fatalf("a failed run = %v; want an error that never shows the password", err)
	}
}

func crmDSN(t *testing.T, bootstrap, name, password string) string {
	t.Helper()
	u, err := url.Parse(bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(name, password)
	u.Path = "/" + name
	return u.String()
}
