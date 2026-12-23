package main

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/config"
)

// The switch is wired only where a device can be kept and sealed; anywhere else the daemon starts
// without it.
func TestPushStoreNeedsADatabaseAndItsSecret(t *testing.T) {
	// The pool dials nothing until it is asked for a connection.
	pool, err := pgxpool.New(t.Context(), "postgres://aura@127.0.0.1:1/aura")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	secret := strings.Repeat("a", 64)
	for name, c := range map[string]struct {
		chat *chatEnv
		want bool
	}{
		"no database":  {&chatEnv{cfg: &config.Config{AuthulaSecret: secret}}, false},
		"no secret":    {&chatEnv{pool: pool, cfg: &config.Config{}}, false},
		"a bad secret": {&chatEnv{pool: pool, cfg: &config.Config{AuthulaSecret: "abc"}}, false},
		"both":         {&chatEnv{pool: pool, cfg: &config.Config{AuthulaSecret: secret}}, true},
	} {
		if store, ok := pushStore(c.chat); ok != c.want || (store != nil) != c.want {
			t.Errorf("%s: pushStore = %v, %t; want wired %t", name, store, ok, c.want)
		}
	}
}
