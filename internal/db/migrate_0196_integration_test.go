//go:build db_integration

package db

import (
	"context"
	"testing"
	"time"
)

// 0196 adds the push keys and the devices. A device is written only in its person's scope; claiming
// its address from another scope takes it, from none too. Down leaves nothing, over live rows.
func TestMigrate0196AddsPushDevicesAndReverts(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	admin, migrateURL, appURL := fresh0093Database(t, ctx, "aura_migrate0196_push_devices")
	if _, err := Migrate(ctx, migrateURL); err != nil {
		t.Fatal(err)
	}
	app, err := Open(ctx, &Config{URL: appURL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	insert := func(as string) error {
		tx, err := app.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if err := SetTxIdentity(ctx, tx, as); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO aura.push_devices
(identity_id, device_id, endpoint_enc, endpoint_hash, p256dh, auth_enc, origin)
VALUES ($1, gen_random_uuid(), 'e', 'h', 'p', 'a', 'https://aura.example.it')`, seededOperatorIdentity); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	for _, as := range []string{"", "00000000-0000-0000-0000-0000000000ab"} {
		if insert(as) == nil {
			t.Errorf("the app role wrote a person's device as %q", as)
		}
	}
	if err := insert(seededOperatorIdentity); err != nil {
		t.Fatalf("a person's own device is refused: %v", err)
	}
	if _, err := app.Exec(ctx, `SELECT aura.push_claim_endpoint('other')`); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.push_devices`); n != 1 {
		t.Errorf("claiming another address left %d devices, want 1", n)
	}
	if _, err := app.Exec(ctx, `SELECT aura.push_claim_endpoint('h')`); err != nil {
		t.Fatalf("claim: %v", err)
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM aura.push_devices`); n != 0 {
		t.Errorf("claiming the address left %d devices, want 0", n)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO aura.push_keys (public_key, private_key_enc) VALUES ('p', 'e')`); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO aura.push_keys (id, public_key, private_key_enc) VALUES (false, 'p', 'e')`); err == nil {
		t.Error("the install can hold a second key pair")
	}
	if err := insert(seededOperatorIdentity); err != nil {
		t.Fatal(err)
	}

	if err := MigrateSteps(ctx, migrateURL, -1); err != nil {
		t.Fatalf("down: %v", err)
	}
	if tableExists(t, ctx, admin, "push_devices") || tableExists(t, ctx, admin, "push_keys") {
		t.Error("a table survived the down")
	}
	if n := count(t, ctx, admin, `SELECT count(*) FROM pg_proc WHERE proname = 'push_claim_endpoint'`); n != 0 {
		t.Error("the function survived the down")
	}
	if err := MigrateSteps(ctx, migrateURL, 1); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
