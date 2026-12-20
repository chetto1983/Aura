//go:build db_integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/onboarding"
)

// With a readable Profile, quiet hours, the mail alert watch and its switch all read the zone
// the person set there, not the deployment's: TestQuietHoursAndAlertsReadTheSameZone proves the
// fallback, this the Profile it falls back from.
func TestQuietHoursAndAlertsReadTheProfileZone(t *testing.T) {
	pool := pgtest.MigratedPool(t)
	identityID := pgtest.SeedIdentity(t, pool, "profile-zone")
	ctx := context.Background()
	if err := onboarding.NewProfileStore(pool).Save(ctx, identityID, onboarding.Answers{Timezone: "Asia/Tokyo"}); err != nil {
		t.Fatalf("save the Profile zone: %v", err)
	}
	chat := &chatEnv{pool: pool, cfg: &config.Config{Timezone: "Europe/Rome"}}
	quiet, ok := quietHours(chat)
	if !ok {
		t.Fatal("no quiet hours with a pool")
	}
	watch := newMailAlertWatch(chat)
	if watch == nil {
		t.Fatal("no mail alert watch with a pool")
	}
	for name, zone := range map[string]func(context.Context, string) *time.Location{
		"quiet hours": quiet.Zone, "mail alerts": watch.Zone, "mail alert switch": newMailAlert(chat).zones.Location,
	} {
		if got := zone(ctx, identityID).String(); got != "Asia/Tokyo" {
			t.Errorf("%s read %q, not the Profile's Asia/Tokyo", name, got)
		}
	}
}
