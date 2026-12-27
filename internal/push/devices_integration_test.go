//go:build db_integration

package push

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/dbtest/pgtest"
)

func listed(t *testing.T, store *Store, person string) []Listed {
	t.Helper()
	list, err := store.List(t.Context(), person)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	return list
}

func remove(t *testing.T, store *Store, person, device string) {
	t.Helper()
	if err := store.Remove(t.Context(), person, device); err != nil {
		t.Errorf("Remove: %v", err)
	}
}

// refused renews a device the person removed.
func refused(t *testing.T, store *Store, person string, d Device) {
	t.Helper()
	added, err := store.Save(t.Context(), person, d, true)
	if added || !errors.Is(err, ErrRemoved) {
		t.Errorf("renewing a removed device = %t, %v; want ErrRemoved", added, err)
	}
}

func TestRemovedDeviceIsNotRenewed(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := testStore(t, pool, "a")
	anna := pgtest.SeedIdentity(t, pool, "push")
	phone := newBrowser(t).device
	save(t, store, anna, phone)
	remove(t, store, anna, phone.ID)
	remove(t, store, anna, phone.ID)

	renewed, cleared := phone, phone
	renewed.Endpoint, cleared.ID = newBrowser(t).device.Endpoint, uuid.NewString()
	for name, d := range map[string]Device{
		"as it was": phone, "with a subscription the browser renewed": renewed, "under a new id": cleared,
	} {
		refused(t, store, anna, d)
		if got, shown := devices(t, store, anna), listed(t, store, anna); len(got) != 0 || len(shown) != 0 {
			t.Errorf("%s, a removed device is back: told %+v, listed %+v", name, got, shown)
		}
	}

	if !save(t, store, anna, phone) {
		t.Error("turned on again, the device does not say it is new: it would get no welcome")
	}
	if got := devices(t, store, anna); len(got) != 1 || got[0] != phone {
		t.Errorf("turned on again, the devices are %+v", got)
	}
	if added, err := store.Save(t.Context(), anna, phone, true); added || err != nil {
		t.Errorf("renewing it after that = %t, %v", added, err)
	}

	remove(t, store, anna, phone.ID)
	if !save(t, store, anna, cleared) || len(listed(t, store, anna)) != 1 {
		t.Error("the browser cannot be turned on under a new id")
	}
	remove(t, store, anna, cleared.ID)
	refused(t, store, anna, phone)
}

// A removal is one person's: whoever else uses that browser turns it on, and the mark survives them.
func TestRemovedDeviceIsFreeForAnotherPerson(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := testStore(t, pool, "a")
	anna, bruno := pgtest.SeedIdentity(t, pool, "push"), pgtest.SeedIdentity(t, pool, "push")
	for _, renew := range []bool{false, true} {
		tablet := newBrowser(t).device
		save(t, store, anna, tablet)
		remove(t, store, anna, tablet.ID)
		if added, err := store.Save(t.Context(), bruno, tablet, renew); !added || err != nil {
			t.Fatalf("bruno's save, renew %t = %t, %v; want a new device", renew, added, err)
		}
		refused(t, store, anna, tablet)
		if got := devices(t, store, bruno); len(got) != 1 || got[0] != tablet {
			t.Errorf("a renewal refused to anna left bruno %+v", got)
		}
		save(t, store, anna, tablet)
		if hers, his := devices(t, store, anna), devices(t, store, bruno); len(hers) != 1 || len(his) != 0 {
			t.Errorf("turned on by anna again, she has %d and bruno %d", len(hers), len(his))
		}
		remove(t, store, anna, tablet.ID)
	}
}

// A sign-out takes the device off and marks nothing: at the next sign-in it renews itself.
func TestLeavingLeavesNoMark(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := testStore(t, pool, "a")
	anna, bruno := pgtest.SeedIdentity(t, pool, "push"), pgtest.SeedIdentity(t, pool, "push")
	phone := newBrowser(t).device
	leave := func(person string) {
		t.Helper()
		if err := store.Leave(t.Context(), person, phone.ID); err != nil {
			t.Fatalf("Leave: %v", err)
		}
	}
	save(t, store, anna, phone)
	leave(bruno)
	if got := devices(t, store, anna); len(got) != 1 {
		t.Fatalf("bruno's sign-out left anna %+v", got)
	}
	leave(anna)
	leave(anna)
	if got := devices(t, store, anna); len(got) != 0 {
		t.Fatalf("signed out, anna still has %+v", got)
	}
	if added, err := store.Save(t.Context(), anna, phone, true); !added || err != nil {
		t.Errorf("renewing it after a sign-out = %t, %v; want it back", added, err)
	}
	remove(t, store, anna, phone.ID)
	leave(anna)
	refused(t, store, anna, phone)
}

func TestRemovalRacingRenewals(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := testStore(t, pool, "a")
	anna := pgtest.SeedIdentity(t, pool, "push")
	for range 10 {
		phone := newBrowser(t).device
		phone.ID = uuid.NewString()
		save(t, store, anna, phone)
		var wg sync.WaitGroup
		for i := range 8 {
			wg.Go(func() {
				if i == 4 {
					remove(t, store, anna, phone.ID)
					return
				}
				if _, err := store.Save(t.Context(), anna, phone, true); err != nil && !errors.Is(err, ErrRemoved) {
					t.Errorf("Save: %v", err)
				}
			})
		}
		wg.Wait()
		if got := devices(t, store, anna); len(got) != 0 {
			t.Fatal("a renewal undid a removal")
		}
		refused(t, store, anna, phone)
	}
}

func TestListTellsNoAddress(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := testStore(t, pool, "a")
	anna := pgtest.SeedIdentity(t, pool, "push")
	asJSON := func() string {
		t.Helper()
		out, err := json.Marshal(listed(t, store, anna))
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if got := asJSON(); got != "[]" {
		t.Errorf("a person with no devices reads %s", got)
	}
	phone := newBrowser(t).device
	phone.UserAgent = "Mozilla/5.0 (Linux; Android 10; K) Chrome/159.0 Mobile Safari/537.36 " + strings.Repeat("x", 2<<10)
	save(t, store, anna, phone)
	if got, want := asJSON(), `[{"id":"`+phone.ID+`","name":"Chrome · Android"}]`; got != want {
		t.Errorf("the list is %s, want %s and nothing else", got, want)
	}
	phone.UserAgent = "Mozilla/5.0 (X11; Linux x86_64) Firefox/160.0"
	if _, err := store.Save(t.Context(), anna, phone, true); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, store, anna); len(got) != 1 || got[0].Name != "Firefox · Linux" {
		t.Errorf("after a renewal the list is %+v, want the name the browser has now", got)
	}
}

func TestAnotherPersonsDeviceIsNotListed(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	store := testStore(t, pool, "a")
	anna, bruno := pgtest.SeedIdentity(t, pool, "push"), pgtest.SeedIdentity(t, pool, "push")
	phone := newBrowser(t).device
	save(t, store, anna, phone)
	if got := listed(t, store, bruno); len(got) != 0 {
		t.Errorf("bruno reads %+v", got)
	}
	remove(t, store, bruno, phone.ID)
	if got := listed(t, store, anna); len(got) != 1 || got[0].ID != phone.ID {
		t.Errorf("after bruno's removal anna reads %+v", got)
	}
}
