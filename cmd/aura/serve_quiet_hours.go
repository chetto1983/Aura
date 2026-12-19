package main

import (
	"context"
	"time"

	"github.com/chetto1983/aura/internal/cron"
)

// quietHours is each person's own "Non disturbare" row on the zone of their Profile, the one the
// dispatcher reads at every notice and the cockpit saves, so a window set in Impostazioni holds
// from the next notice with no restart. Without a database nobody has quiet hours.
func quietHours(chat *chatEnv) (cron.QuietHours, bool) {
	if chat.pool == nil || chat.cfg == nil {
		return cron.QuietHours{}, false
	}
	return cron.QuietHours{Store: cron.New(chat.pool), Zone: chat.pimWatch().locale.Location}, true
}

// quietHoursEnd is the dispatcher's quiet hours, nil without a database.
func quietHoursEnd(chat *chatEnv) func(ctx context.Context, identityID string) (time.Time, bool) {
	quiet, ok := quietHours(chat)
	if !ok {
		return nil
	}
	return quiet.End
}
