package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/onboarding"
)

type stubProfiles struct {
	answers onboarding.Answers
	found   bool
	err     error
	zone    string
}

func (s stubProfiles) Load(context.Context, string) (onboarding.Answers, bool, error) {
	return s.answers, s.found, s.err
}

func (s stubProfiles) Timezone(context.Context, string) string { return s.zone }

func TestProfileLocaleReadsTheProfileZoneThenTheDeployment(t *testing.T) {
	rome, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	italian := profileLocale{profiles: stubProfiles{answers: onboarding.Answers{Lang: "it"}, found: true, zone: "Europe/Rome"}, deployment: time.UTC}
	if got := italian.Language(ctx, "id"); got != locale.LangIT {
		t.Fatalf("lang = %q", got)
	}
	if got := italian.Location(ctx, "id"); got.String() != rome.String() {
		t.Fatalf("zone = %v", got)
	}
	nobody := profileLocale{profiles: stubProfiles{}, deployment: rome}
	if got := nobody.Language(ctx, "id"); got != locale.LangEN {
		t.Fatalf("lang = %q", got)
	}
	if got := nobody.Location(ctx, "id"); got != rome {
		t.Fatalf("an empty Profile zone must fall back to the deployment's: %v", got)
	}
	unknown := profileLocale{profiles: stubProfiles{zone: "Mars/Olympus"}, deployment: rome}
	if got := unknown.Location(ctx, "id"); got != time.UTC {
		t.Fatalf("an unknown zone name reads as UTC: %v", got)
	}
	broken := profileLocale{profiles: stubProfiles{err: errors.New("broken"), found: true}, deployment: time.UTC}
	if got := broken.Language(ctx, "id"); got != locale.LangEN {
		t.Fatalf("lang = %q", got)
	}
}

func TestProfileLocaleNeverPanicsWithoutAPoolOrAConfig(t *testing.T) {
	ctx := context.Background()
	for name, chat := range map[string]*chatEnv{"no pool, no config": {}, "no pool": {cfg: &config.Config{Timezone: "Europe/Rome"}}} {
		l := chat.locale()
		if got := l.Language(ctx, "id"); got != locale.LangEN {
			t.Errorf("%s: lang = %q", name, got)
		}
		if got := l.Location(ctx, "id"); got == nil {
			t.Errorf("%s: no zone", name)
		}
	}
	rome := (&chatEnv{cfg: &config.Config{Timezone: "Europe/Rome"}}).locale().Location(ctx, "id")
	if rome.String() != "Europe/Rome" {
		t.Fatalf("deployment zone = %v", rome)
	}
}

func TestQuietHoursAndAlertsReadTheSameZone(t *testing.T) {
	pool := unreachablePool(t)
	t.Cleanup(pool.Close)
	chat := &chatEnv{pool: pool, cfg: &config.Config{Timezone: "Europe/Rome"}}
	quiet, ok := quietHours(chat)
	if !ok {
		t.Fatal("no quiet hours with a pool")
	}
	watch := newMailAlertWatch(chat)
	if watch == nil {
		t.Fatal("no mail alert watch with a pool")
	}
	ctx := context.Background()
	want := chat.locale().Location(ctx, "00000000-0000-0000-0000-000000000001").String()
	if want != "Europe/Rome" {
		t.Fatalf("the Profile is unreadable here, so the deployment zone answers: %q", want)
	}
	for name, zone := range map[string]func(context.Context, string) *time.Location{
		"quiet hours": quiet.Zone, "mail alerts": watch.Zone, "mail alert switch": newMailAlert(chat).zones.Location,
	} {
		if got := zone(ctx, "00000000-0000-0000-0000-000000000001").String(); got != want {
			t.Errorf("%s read %q, not %q", name, got, want)
		}
	}
}
