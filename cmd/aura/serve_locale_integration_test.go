//go:build db_integration

package main

import (
	"context"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/dbtest/pgtest"
	"github.com/chetto1983/aura/internal/mailfollow"
	"github.com/chetto1983/aura/internal/onboarding"
)

// With a readable Profile, quiet hours and the sweep of the followed mails both read the zone
// the person set there, not the deployment's: TestQuietHoursAndFollowedMailsReadTheSameZone proves the
// fallback, this the Profile it falls back from.
func TestQuietHoursAndFollowedMailsReadTheProfileZone(t *testing.T) {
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
	for name, zone := range map[string]func(context.Context, string) *time.Location{
		"quiet hours": quiet.Zone, "followed mails": mailFollowHandler(chat).Watch.(routedSweep).MailFollows.(*mailfollow.Watch).Zone,
	} {
		if got := zone(ctx, identityID).String(); got != "Asia/Tokyo" {
			t.Errorf("%s read %q, not the Profile's Asia/Tokyo", name, got)
		}
	}
}
