package main

import (
	"time"

	"github.com/chetto1983/aura/internal/activity"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/mailalert"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// newActivityReader is the Activity panel's read: the scheduler's runs and next tasks and the
// decided approvals and the mail alerts, on each person's own zone. Without a database there is nothing to read.
func newActivityReader(chat *chatEnv) (activity.Reader, bool) {
	if chat.pool == nil {
		return activity.Reader{}, false
	}
	return activity.Reader{
		Scheduler: cron.New(chat.pool),
		Approvals: toolapprovals.NewStore(chat.pool),
		Mail:      mailalert.NewStore(chat.pool),
		Zone:      chat.locale().Location,
		Now:       time.Now,
	}, true
}
