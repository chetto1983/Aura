package main

import (
	"time"

	"github.com/chetto1983/aura/internal/cron"
)

// quietHoursEnd is the dispatcher's quiet hours: each task's person's own "Non disturbare" row,
// read at every notice, so a window set in Impostazioni holds from the next notice with no
// restart. Without a database nobody has quiet hours, and it is nil.
func quietHoursEnd(chat *chatEnv, store *cron.Store) func(identityID, tz string) (time.Time, bool) {
	if chat.pool == nil {
		return nil
	}
	return cron.QuietHours{Reader: store}.End
}
