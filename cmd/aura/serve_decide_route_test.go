package main

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/settings"
)

// The sidecar's address is read when the wiring first asks, which is after main has loaded .env,
// and the answer is then the process's for good: the tick's route and the cockpit's flag see one read.
func TestDecideBootIsReadOnceWhenFirstAsked(t *testing.T) {
	boot := newDecideBoot()
	t.Setenv("AURA_DECIDE_BASE_URL", "http://aura-llama-decide:8085")
	if got := boot().BaseURL; got != "http://aura-llama-decide:8085" {
		t.Fatalf("BaseURL = %q, want the address set before the first read", got)
	}
	t.Setenv("AURA_DECIDE_BASE_URL", "http://elsewhere.example:1")
	if got := boot().BaseURL; got != "http://aura-llama-decide:8085" {
		t.Fatalf("BaseURL = %q after the environment moved, want the first read", got)
	}
}

// noSettings is an aura.settings with no row.
type noSettings struct{}

func (noSettings) List(context.Context) ([]sqlc.AuraSettings, error) { return nil, nil }

func (noSettings) Secret(context.Context, string) (string, error) { return "", nil }

// The overlay copies AURA_DECIDE_MODEL's row into the environment. Once the person deletes the row,
// the tick must fall back to what the deployment itself named, so the boot read comes first.
func TestTheDecideBootIsReadBeforeTheOverlay(t *testing.T) {
	saved := bootDecide
	t.Cleanup(func() { bootDecide = saved })
	bootDecide = newDecideBoot()
	t.Setenv("AURA_DECIDE_MODEL", "vendor/from-the-environment")
	t.Setenv("OPENROUTER_API_KEY", "sk-from-the-environment")
	pool := unreachablePool(t)
	ops := bootSettingsOps{overlay: func(context.Context, *pgxpool.Pool) error {
		t.Setenv("AURA_DECIDE_MODEL", "vendor/from-the-row")
		return nil
	}}
	cfg := validBootConfig()
	load := func() (*config.Config, error) { return cfg, nil }
	open := func(context.Context, *db.Config) (*pgxpool.Pool, error) { return pool, nil }
	if _, _, err := resolveConfigAndPoolWithSettings(context.Background(), load, open, ops); err != nil {
		t.Fatal(err)
	}
	pool.Close()

	route, err := settings.DecideRoute(context.Background(), noSettings{}, bootDecideLookup)
	if err != nil {
		t.Fatal(err)
	}
	if route.Model != "vendor/from-the-environment" {
		t.Fatalf("with the row deleted the route is %q, want the environment's own model", route.Model)
	}
	if key, err := route.Key(context.Background()); err != nil || key != "sk-from-the-environment" {
		t.Fatalf("key = %q, %v: the other names read the environment", key, err)
	}
}
