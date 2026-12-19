package main

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/config"
)

// Without a database nobody has quiet hours; with one, the dispatcher and the cockpit share the
// window on the person's Profile zone.
func TestQuietHoursReadThePersonsZone(t *testing.T) {
	if end := quietHoursEnd(&chatEnv{}); end != nil {
		t.Fatal("quiet hours without a database")
	}
	pool, err := pgxpool.New(context.Background(), "postgres://unused:unused@127.0.0.1:1/unused")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	quiet, ok := quietHours(&chatEnv{pool: pool, cfg: &config.Config{}})
	if !ok || quiet.Store == nil || quiet.Zone == nil {
		t.Fatalf("quiet hours %+v, %v; want the store and the Profile zone", quiet, ok)
	}
}
