package main

import (
	"time"

	"github.com/chetto1983/aura/internal/activity"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/toolapprovals"
)

// newActivityReader is the Activity panel's read: the scheduler's runs and next tasks, the
// background jobs and the decided approvals, on each person's own zone. Without a database there is nothing to read.
func newActivityReader(chat *chatEnv) (activity.Reader, bool) {
	if chat.pool == nil {
		return activity.Reader{}, false
	}
	return activity.Reader{
		Scheduler: cron.New(chat.pool),
		Approvals: toolapprovals.NewStore(chat.pool),
		Jobs:      documents.NewPostgresIngestionJobStore(chat.pool),
		Zone:      chat.locale().Location,
		Now:       time.Now,
	}, true
}
