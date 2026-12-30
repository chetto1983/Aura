package main

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/locale"
	"github.com/chetto1983/aura/internal/onboarding"
)

// profileLocale reads an identity's language and zone at use, so a profile change needs no
// restart. A profile that cannot be read writes English in the deployment's zone.
type profileLocale struct {
	profiles   profileReader
	deployment *time.Location
}

// profileReader is the seam over *onboarding.ProfileStore.
type profileReader interface {
	Load(ctx context.Context, identityID string) (onboarding.Answers, bool, error)
	Timezone(ctx context.Context, identityID string) string
}

func (l profileLocale) Language(ctx context.Context, identityID string) locale.Lang {
	answers, found, err := l.profiles.Load(ctx, identityID)
	if err != nil || !found {
		return locale.LangEN
	}
	return locale.ResolveLang(answers.Lang)
}

func (l profileLocale) Location(ctx context.Context, identityID string) *time.Location {
	if zone := strings.TrimSpace(l.profiles.Timezone(ctx, identityID)); zone != "" {
		return tools.LocationOrUTC(zone)
	}
	return l.deployment
}

// locale is where quiet hours, the followed mails and the memory tidy read a person's zone and language.
// Without a pool nobody has a profile, and without a config the deployment's zone is UTC; neither
// is an error.
func (c *chatEnv) locale() locale.Locale { return newLocale(c.pool, c.cfg) }

// newLocale is locale for what is built before the chat environment is, such as the MCP mounts.
func newLocale(pool *pgxpool.Pool, cfg *config.Config) locale.Locale {
	deployment := time.UTC
	if cfg != nil {
		deployment = tools.LocationOrUTC(cfg.Timezone)
	}
	return profileLocale{profiles: onboarding.NewProfileStore(pool), deployment: deployment}
}
