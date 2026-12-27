//go:build db_integration

package db

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// versionOf is the number a migration has, which is given when it lands.
func versionOf(t *testing.T, name string) int {
	t.Helper()
	files, err := filepath.Glob("migrations/*_" + name + ".up.sql")
	if err != nil || len(files) != 1 {
		t.Fatalf("the migration is %v, %v; want one file", files, err)
	}
	number, _, _ := strings.Cut(filepath.Base(files[0]), "_")
	version, err := strconv.Atoi(number)
	if err != nil {
		t.Fatal(err)
	}
	return version
}

// A device its person removed keeps its mark, whoever claims its address; there is one live device
// for each address. Down takes the marked rows, which would break the older unique address.
func TestMigratePushDevicesListKeepsMarksAndReverts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	version := versionOf(t, "push_devices_list")
	admin, migrateURL, appURL := fresh0093Database(t, ctx, "aura_migrate_push_devices_list")
	migrateToVersion(t, ctx, migrateURL, admin, version-1)
	insert := func(hash, columns, values string) error {
		_, err := admin.Exec(ctx, `INSERT INTO aura.push_devices
(identity_id, device_id, endpoint_enc, endpoint_hash, p256dh, auth_enc, origin`+columns+`)
VALUES ($1, gen_random_uuid(), 'e', $2, 'p', 'a', 'https://aura.example.it'`+values+`)`, seededOperatorIdentity, []byte(hash))
		return err
	}
	if err := insert("before", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up over a saved device: %v", err)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.push_devices
WHERE name = '' AND reached_at IS NULL AND failing_since IS NULL AND removed_at IS NULL`); n != 1 {
		t.Error("a device saved before is not live, nameless and never reached")
	}
	for range 2 {
		if err := insert("h", ", removed_at", ", now()"); err != nil {
			t.Fatalf("a mark is refused: %v", err)
		}
	}
	if err := insert("h", "", ""); err != nil {
		t.Fatalf("a live device is refused beside the marks of its address: %v", err)
	}
	if insert("h", "", "") == nil {
		t.Error("two live devices have one address")
	}
	app, err := Open(ctx, &Config{URL: appURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	if _, err := app.Exec(ctx, `SELECT aura.push_claim_endpoint('h')`); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if live, marks := count(t, ctx, admin, `SELECT count(*) FROM aura.push_devices WHERE removed_at IS NULL`),
		count(t, ctx, admin, `SELECT count(*) FROM aura.push_devices WHERE removed_at IS NOT NULL`); live != 1 || marks != 2 {
		t.Errorf("claiming the address left %d live devices and %d marks, want the other device and both marks", live, marks)
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.push_devices`); n != 1 {
		t.Errorf("down left %d devices, want the live one", n)
	}
	if insert("before", "", "") == nil {
		t.Error("down did not bring back one device for each address")
	}
	if _, err := app.Exec(ctx, `SELECT aura.push_claim_endpoint('before')`); err != nil {
		t.Fatalf("claim after down: %v", err)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.push_devices`); n != 0 {
		t.Errorf("claiming the address after down left %d devices, want 0", n)
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
