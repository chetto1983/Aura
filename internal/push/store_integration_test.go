//go:build db_integration

package push

import (
	"encoding/hex"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
)

// testStore is a store whose secret is one digit, 64 times: another digit is another secret.
func testStore(t *testing.T, pool *pgxpool.Pool, digit string) *Store {
	t.Helper()
	store, err := New(pool, strings.Repeat(digit, 64))
	if err != nil {
		t.Fatal(err)
	}
	return store
}

// save turns the device on, as the switch does.
func save(t *testing.T, store *Store, person string, d Device) bool {
	t.Helper()
	added, err := store.Save(t.Context(), person, d, false)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	return added
}

func devices(t *testing.T, store *Store, person string) []Device {
	t.Helper()
	list, err := store.Devices(t.Context(), person)
	if err != nil {
		t.Fatalf("Devices: %v", err)
	}
	return list
}

func TestPublicKeyIsMadeOnce(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	if _, err := pool.Exec(t.Context(), `DELETE FROM aura.push_keys`); err != nil {
		t.Fatal(err)
	}
	race := func(store *Store) string {
		t.Helper()
		keys := make([]string, 8)
		var wg sync.WaitGroup
		for i := range keys {
			wg.Go(func() {
				key, err := store.PublicKey(t.Context())
				if err != nil {
					t.Errorf("PublicKey: %v", err)
				}
				keys[i] = key
			})
		}
		wg.Wait()
		for _, key := range keys {
			if key == "" || key != keys[0] {
				t.Fatalf("eight callers were given different keys: %v", keys)
			}
		}
		return keys[0]
	}
	first := race(testStore(t, pool, "a"))
	if again := race(testStore(t, pool, "a")); again != first {
		t.Errorf("after a restart the key is %s, want the stored %s", again, first)
	}
	other := testStore(t, pool, "b")
	if race(other) == first {
		t.Error("another secret answers a key whose private half it cannot open")
	}
	// The pair Send reads is the replaced one: it gets as far as the record's size.
	err := other.Send(t.Context(), newBrowser(t).device, Message{Title: strings.Repeat("a", 2048)})
	if err == nil || !strings.Contains(err.Error(), "maximum length") {
		t.Errorf("a send with the replaced pair = %v, want the encryption's own refusal", err)
	}
}

func TestSaveMovesADeviceBetweenPeople(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := testStore(t, pool, "a")
	anna, bruno := pgtest.SeedIdentity(t, pool, "push"), pgtest.SeedIdentity(t, pool, "push")
	phone := newBrowser(t).device
	if !save(t, store, anna, phone) {
		t.Error("the first save says the device was there")
	}
	if save(t, store, anna, phone) {
		t.Error("the same device saved again says it is new")
	}
	if got := devices(t, store, anna); len(got) != 1 || got[0] != phone {
		t.Fatalf("anna's devices = %+v, want the one saved", got)
	}

	if !save(t, store, bruno, phone) {
		t.Error("a device new to bruno says it was there")
	}
	if got := devices(t, store, anna); len(got) != 0 {
		t.Errorf("anna still has %d devices on bruno's browser", len(got))
	}
	if got := devices(t, store, bruno); len(got) != 1 || got[0] != phone {
		t.Errorf("bruno's devices = %+v, want the one saved", got)
	}

	renewed := newBrowser(t).device
	if save(t, store, bruno, renewed) {
		t.Error("a renewed subscription of the same device says it is new")
	}
	if got := devices(t, store, bruno); len(got) != 1 || got[0] != renewed {
		t.Errorf("bruno's devices = %+v, want the renewed one alone", got)
	}
	renewed.ID = uuid.NewString()
	save(t, store, bruno, renewed)
	if got := devices(t, store, bruno); len(got) != 1 || got[0].ID != renewed.ID {
		t.Errorf("bruno's devices = %+v, want one under the browser's new id", got)
	}
}

func TestDeviceSavesRacing(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := testStore(t, pool, "a")
	people := []string{pgtest.SeedIdentity(t, pool, "push"), pgtest.SeedIdentity(t, pool, "push")}
	phone := newBrowser(t).device
	race := func(people []string) (news int) {
		t.Helper()
		var mu sync.Mutex
		var wg sync.WaitGroup
		for i := range 16 {
			wg.Go(func() {
				added, err := store.Save(t.Context(), people[i%len(people)], phone, i%3 == 0)
				if err != nil {
					t.Errorf("Save: %v", err)
				}
				mu.Lock()
				defer mu.Unlock()
				if added {
					news++
				}
			})
		}
		wg.Wait()
		return news
	}
	if news := race(people[:1]); news != 1 {
		t.Errorf("%d of one person's saves say the device is new, want one", news)
	}
	race(people)
	if held := len(devices(t, store, people[0])) + len(devices(t, store, people[1])); held != 1 {
		t.Errorf("two people racing hold the browser %d times, want once", held)
	}
}

func TestDevicesAreTheirPersonsOwn(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := testStore(t, pool, "a")
	anna, bruno := pgtest.SeedIdentity(t, pool, "push"), pgtest.SeedIdentity(t, pool, "push")
	phone := newBrowser(t).device
	save(t, store, anna, phone)
	if got := devices(t, store, bruno); len(got) != 0 {
		t.Errorf("bruno sees %+v", got)
	}
	if err := store.Remove(t.Context(), bruno, phone.ID); err != nil {
		t.Errorf("removing a missing device = %v, want nil", err)
	}
	err := db.WithIdentityTx(t.Context(), pool, bruno, func(q *sqlc.Queries) error {
		id, err := parseUUID(anna)
		if err != nil {
			return err
		}
		rows, err := q.ListPushDevices(t.Context(), id)
		if len(rows) != 0 {
			t.Error("the policies let bruno read anna's row")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := devices(t, store, anna); len(got) != 1 {
		t.Fatalf("anna has %d devices after bruno's remove, want 1", len(got))
	}
	if err := store.Remove(t.Context(), anna, phone.ID); err != nil {
		t.Fatal(err)
	}
	if got := devices(t, store, anna); len(got) != 0 {
		t.Errorf("anna still has %+v", got)
	}
}

// After AURA_AUTHULA_SECRET changes, a device that was not saved again cannot be read: the ones
// that were still get their notices.
func TestDevicesOfAnotherSecretAreLeftOut(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	anna := pgtest.SeedIdentity(t, pool, "push")
	stale, fresh := newBrowser(t).device, newBrowser(t).device
	fresh.ID = uuid.NewString()
	save(t, testStore(t, pool, "a"), anna, stale)
	store := testStore(t, pool, "b")
	save(t, store, anna, fresh)
	if got := devices(t, store, anna); len(got) != 1 || got[0] != fresh {
		t.Errorf("devices = %+v, want the one this secret opens", got)
	}
}

func TestDeviceIsKeptSealedOrNotAtAll(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := testStore(t, pool, "a")
	anna := pgtest.SeedIdentity(t, pool, "push")
	phone := newBrowser(t).device
	save(t, store, anna, phone)
	var row string
	err := db.WithIdentityTxRaw(t.Context(), pool, anna, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT d::text FROM aura.push_devices d WHERE identity_id = $1`, anna).Scan(&row)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{phone.Endpoint, phone.Auth} {
		if strings.Contains(row, secret) || strings.Contains(row, hex.EncodeToString([]byte(secret))) {
			t.Errorf("the row holds %q in the clear", secret)
		}
	}
	for name, spoil := range map[string]func(*Device){
		"endpoint": func(d *Device) { d.Endpoint = "https://example.com/x" },
		"keys":     func(d *Device) { d.Auth = "x" },
		"id":       func(d *Device) { d.ID = "non-un-uuid" },
	} {
		bad := newBrowser(t).device
		bad.ID = uuid.NewString()
		spoil(&bad)
		if _, err := store.Save(t.Context(), anna, bad, false); err == nil {
			t.Errorf("a device with a bad %s was saved", name)
		}
	}
	if got := devices(t, store, anna); len(got) != 1 || got[0] != phone {
		t.Errorf("devices = %+v after the refused saves, want the first alone", got)
	}
}
