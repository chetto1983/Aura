package push

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// unreachablePool dials a port nobody listens on, and only when it is asked for a connection.
func unreachablePool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), "postgres://aura@127.0.0.1:1/aura")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestNewNeedsADatabaseAndASecret(t *testing.T) {
	if _, err := New(nil, strings.Repeat("a", 64)); err == nil {
		t.Error("a store without a database was built")
	}
	if _, err := New(unreachablePool(t), "abc"); err == nil {
		t.Error("a store with a malformed secret was built")
	}
}

// With the database down every call fails: no key, no device and no "sent" that is not so.
func TestStoreFailsClosedWithoutItsDatabase(t *testing.T) {
	store, err := New(unreachablePool(t), strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	const person = "0b0e7a52-6f0e-4a53-9f43-0d6d2a3a8f22"
	phone := newBrowser(t).device
	phone.Endpoint = "https://fcm.googleapis.com/very-secret-endpoint"
	for name, call := range map[string]func(context.Context) (bool, error){
		"PublicKey": func(ctx context.Context) (bool, error) {
			key, err := store.PublicKey(ctx)
			return key != "", err
		},
		"Save": func(ctx context.Context) (bool, error) { return store.Save(ctx, person, phone, false) },
		"Devices": func(ctx context.Context) (bool, error) {
			list, err := store.Devices(ctx, person)
			return len(list) != 0, err
		},
		"List": func(ctx context.Context) (bool, error) {
			list, err := store.List(ctx, person)
			return len(list) != 0, err
		},
		"Remove": func(ctx context.Context) (bool, error) { return false, store.Remove(ctx, person, phone.ID) },
		"Leave":  func(ctx context.Context) (bool, error) { return false, store.Leave(ctx, person, phone.ID) },
		"Send": func(ctx context.Context) (bool, error) {
			return false, store.Send(ctx, phone, Message{Title: "Titolo segreto"})
		},
		"Tell": func(ctx context.Context) (bool, error) {
			return false, store.Tell(ctx, person, phone, Message{Title: "Titolo segreto"})
		},
	} {
		answered, err := call(t.Context())
		if answered {
			t.Errorf("%s answered without a database", name)
		}
		assertSaysOnly(t, err, "push: ")
	}
	for name, err := range map[string]error{
		"Remove":  store.Remove(t.Context(), person, "x"),
		"Leave":   store.Leave(t.Context(), person, "x"),
		"Devices": func() error { _, err := store.Devices(t.Context(), "x"); return err }(),
		"List":    func() error { _, err := store.List(t.Context(), "x"); return err }(),
		"Tell":    store.Tell(t.Context(), "x", phone, Message{}),
	} {
		if err == nil || !strings.Contains(err.Error(), "not a uuid") {
			t.Errorf("%s of an id that is not a uuid = %v", name, err)
		}
	}
}
