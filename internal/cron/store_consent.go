package cron

import (
	"context"
	"errors"
	"fmt"

	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgtype"
)

// consentGranted is the event kind of a subject the operator approved on the task's card.
const consentGranted = "granted"

var errConsentIncomplete = errors.New("create task with consent: the consent needs subjects, a source and the origin call")

// CreateTaskWithConsent creates a task, its consent rows and one `granted` event per subject in
// one transaction bound to the task's owner, whose row-level security both consent tables
// enforce (migration 0165). source is what granted it, the card's pause token. A create for an
// origin call that already holds a task returns that task and writes nothing more, so an accept
// delivered twice yields one task with one consent.
func (s *Store) CreateTaskWithConsent(ctx context.Context, p CreateTaskParams, subjects []consent.Subject, source string) (Task, error) {
	if len(subjects) == 0 || source == "" || p.OriginToolCallID == "" {
		return Task{}, errConsentIncomplete
	}
	owner, err := db.ParseUUID("task owner", p.IdentityID)
	if err != nil {
		return Task{}, fmt.Errorf("create task with consent: %w", err)
	}
	actor := p.GrantedBy
	if actor == "" {
		actor = p.IdentityID
	}
	var task Task
	err = db.WithIdentityTx(ctx, s.pool, p.IdentityID, func(q *sqlc.Queries) error {
		row, inserted, err := createTaskRow(ctx, q, p)
		if err != nil {
			return err
		}
		task = taskFromRow(row)
		if !inserted {
			return nil
		}
		for _, subject := range subjects {
			if err := q.InsertTaskConsent(ctx, sqlc.InsertTaskConsentParams{
				TaskID: row.ID, IdentityID: owner, Tool: subject.Tool, Action: subject.Action,
				Recipients: subject.Recipients, Domains: subject.Domains,
				DefinitionDigest: db.OptionalText(subject.DefinitionDigest), Tried: subject.Tried,
			}); err != nil {
				return fmt.Errorf("consent %s %s: %w", subject.Tool, subject.Action, err)
			}
			if err := q.InsertConsentEvent(ctx, sqlc.InsertConsentEventParams{
				TaskID: row.ID, IdentityID: owner, Kind: consentGranted, Tool: subject.Tool, Action: subject.Action,
				Recipients: subject.Recipients, Domains: subject.Domains,
				DefinitionDigest: db.OptionalText(subject.DefinitionDigest), Tried: pgtype.Bool{Bool: subject.Tried, Valid: true},
				Source: source, Actor: actor,
			}); err != nil {
				return fmt.Errorf("consent event %s %s: %w", subject.Tool, subject.Action, err)
			}
		}
		return nil
	})
	if err != nil {
		return Task{}, fmt.Errorf("create task with consent: %w", err)
	}
	return task, nil
}
