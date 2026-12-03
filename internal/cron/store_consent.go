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

// The consent event kinds (migration 0165): a subject the operator approved on the task's card,
// and a call a run was refused against the consent.
const (
	consentGranted = "granted"
	ConsentRefused = "refused"
)

var errConsentIncomplete = errors.New("create task with consent: the consent needs a source and the origin call")

// CreateTaskWithConsent creates a task, its consent rows and one `granted` event per subject in
// one transaction bound to the task's owner, whose row-level security both consent tables
// enforce (migration 0165). source is what granted it, the card's pause token. A task whose runs
// take no destructive action has an empty consent: no row, but one `granted` event with no tool, so
// every accepted card leaves a row in the log, which a task made before consents never has. A
// create for an origin call that already holds a task returns that task and writes nothing more,
// so an accept delivered twice yields one task with one consent.
func (s *Store) CreateTaskWithConsent(ctx context.Context, p CreateTaskParams, subjects []consent.Subject, source string) (Task, error) {
	if source == "" || p.OriginToolCallID == "" {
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
		if len(subjects) == 0 {
			err := q.InsertConsentEvent(ctx, sqlc.InsertConsentEventParams{
				TaskID: row.ID, IdentityID: owner, Kind: consentGranted, Source: source, Actor: actor,
			})
			if err != nil {
				return fmt.Errorf("consent event for an empty consent: %w", err)
			}
			return nil
		}
		for _, subject := range subjects {
			if err := q.InsertTaskConsent(ctx, sqlc.InsertTaskConsentParams{
				TaskID: row.ID, IdentityID: owner, Tool: subject.Tool, Action: subject.Action,
				Recipients: subject.Recipients, Tried: subject.Tried,
			}); err != nil {
				return fmt.Errorf("consent %s %s: %w", subject.Tool, subject.Action, err)
			}
			if err := q.InsertConsentEvent(ctx, sqlc.InsertConsentEventParams{
				TaskID: row.ID, IdentityID: owner, Kind: consentGranted, Tool: subject.Tool, Action: subject.Action,
				Recipients: subject.Recipients, Tried: pgtype.Bool{Bool: subject.Tried, Valid: true},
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

// ConsentEvent is what a run records against its task's consent: the kind (refused), the refusal
// code, and the subject it concerns, with the recipients a send was refused.
type ConsentEvent struct {
	Kind, Code, Tool, Action string
	Recipients               []string
}

// consentByRun is the source and the actor of the events a run writes.
const consentByRun = "run"

// TaskConsent reads the consent of a task in its owner's identity, whose row-level security the
// consent table enforces: read with no identity, it would answer an empty consent for every task.
// A task with no consent rows answers an empty consent: no destructive call is listed, so a run
// is refused every one of them, and every other call runs.
func (s *Store) TaskConsent(ctx context.Context, taskID string) ([]consent.Subject, error) {
	task, err := s.consentTask(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("task consent: %w", err)
	}
	var rows []sqlc.ListTaskConsentRow
	err = db.WithIdentityTx(ctx, s.pool, task.identity, func(q *sqlc.Queries) error {
		rows, err = q.ListTaskConsent(ctx, task.id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("task consent %s: %w", taskID, err)
	}
	out := make([]consent.Subject, len(rows))
	for i, row := range rows {
		out[i] = consent.Subject{Tool: row.Tool, Action: row.Action, Recipients: row.Recipients, Tried: row.Tried}
	}
	return out, nil
}

// RecordConsentEvents appends a run's events to its task's consent log, all or none, in the
// task owner's identity.
func (s *Store) RecordConsentEvents(ctx context.Context, taskID, runID string, events []ConsentEvent) error {
	if len(events) == 0 {
		return nil
	}
	run, err := db.ParseUUID("run", runID)
	if err != nil {
		return fmt.Errorf("record consent events: %w", err)
	}
	task, err := s.consentTask(ctx, taskID)
	if err != nil {
		return fmt.Errorf("record consent events: %w", err)
	}
	return db.WithIdentityTx(ctx, s.pool, task.identity, func(q *sqlc.Queries) error {
		for _, e := range events {
			if err := q.InsertConsentEvent(ctx, sqlc.InsertConsentEventParams{
				TaskID: task.id, IdentityID: task.owner, Kind: e.Kind, Tool: e.Tool, Action: e.Action,
				Recipients: e.Recipients, RunID: run, Source: consentByRun, Actor: consentByRun,
				Code: db.OptionalText(e.Code),
			}); err != nil {
				return fmt.Errorf("record consent event %s %s %s: %w", e.Kind, e.Tool, e.Action, err)
			}
		}
		return nil
	})
}

// consentTask is a task's id and its owner, as the consent tables key them.
type consentTask struct {
	id, owner pgtype.UUID
	identity  string
}

// consentTask reads a task's owner. Only an identity owns a consent: a task owned by the "local"
// sentinel, or by no one, is an error, never an empty read.
func (s *Store) consentTask(ctx context.Context, taskID string) (consentTask, error) {
	id, err := db.ParseUUID("task", taskID)
	if err != nil {
		return consentTask{}, err
	}
	task, err := s.GetTask(ctx, taskID)
	if err != nil {
		return consentTask{}, err
	}
	owner, err := db.ParseUUID("task owner", task.IdentityID)
	if err != nil {
		return consentTask{}, err
	}
	return consentTask{id: id, owner: owner, identity: task.IdentityID}, nil
}
