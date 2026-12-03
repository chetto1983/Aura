package main

import (
	"context"

	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
)

// cronConsents is the scheduler store as the consent seam a scheduled agent_job reads: its task's
// consent, and a `refused` event for each call a run was refused against it.
type cronConsents struct{ *cron.Store }

// TaskConsent is spelled out rather than promoted from the embedded store: deadcode does not
// follow a promoted method called only through an interface, and failed its production gate.
func (c cronConsents) TaskConsent(ctx context.Context, taskID string) ([]consent.Subject, error) {
	return c.Store.TaskConsent(ctx, taskID)
}

func (c cronConsents) RecordRefusals(ctx context.Context, taskID, runID string, refused []handlers.ConsentRefusal) error {
	events := make([]cron.ConsentEvent, len(refused))
	for i, r := range refused {
		events[i] = cron.ConsentEvent{Kind: cron.ConsentRefused, Code: r.Code, Tool: r.Tool, Action: r.Action,
			Recipients: r.Recipients}
	}
	return c.RecordConsentEvents(ctx, taskID, runID, events)
}
