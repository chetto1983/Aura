package main

import (
	"context"
	"fmt"
	"time"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/cron"
	"github.com/chetto1983/aura/internal/cron/handlers"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// trialEvidence reads what a conversation's chat trial ran, for an agent_job's consent card
// (docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md): its ledger's ok
// calls and the message drafts the operator resolved. It reads in the caller's identity, which
// the drafts' row-level security needs, and names each call through the live registry.
type trialEvidence struct {
	pool *pgxpool.Pool
	reg  *tools.Registry
}

func (e trialEvidence) TrialEvidence(ctx context.Context, conversationID string, since time.Time) ([]consent.Evidence, error) {
	conversation, err := db.ParseUUID("conversation", conversationID)
	if err != nil {
		return nil, fmt.Errorf("trial evidence: %w", err)
	}
	var rows []sqlc.ListTrialEvidenceRow
	err = db.WithCallerIdentityTx(ctx, e.pool, func(q *sqlc.Queries) error {
		rows, err = q.ListTrialEvidence(ctx, sqlc.ListTrialEvidenceParams{
			ConversationID: conversation, Since: pgtype.Timestamptz{Time: since, Valid: true},
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("trial evidence: %w", err)
	}
	out := make([]consent.Evidence, 0, len(rows))
	for _, row := range rows {
		if ev, ok := tools.ConsentEvidence(e.reg, row.ToolName, row.Args); ok {
			out = append(out, ev)
		}
	}
	return out, nil
}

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
			Recipients: r.Recipients, Domains: r.Domains}
	}
	return c.RecordConsentEvents(ctx, taskID, runID, events)
}
