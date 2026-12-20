package main

import (
	"time"

	"github.com/chetto1983/aura/internal/activity"
	"github.com/chetto1983/aura/internal/cron"
)

// newActivityReader is the Activity panel's read: the scheduler's runs and next tasks on each
// person's own zone. Without a database there is no schedule to read.
func newActivityReader(chat *chatEnv) (activity.Reader, bool) {
	if chat.pool == nil {
		return activity.Reader{}, false
	}
	return activity.Reader{Scheduler: cron.New(chat.pool), Zone: chat.locale().Location, Now: time.Now}, true
}
