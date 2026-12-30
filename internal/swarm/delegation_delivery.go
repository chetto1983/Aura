package swarm

import (
	"context"
	"errors"
	"fmt"

	"github.com/chetto1983/aura/internal/steer"
)

// ConversationRecorder appends a turn to a job's conversation, once per delivery key.
type ConversationRecorder interface {
	AppendAssistantTurn(ctx context.Context, conversationID, deliveryKey, text string) error
}

// JobResults is the queue a worker's report waits in for its job's answer. *steer.PostgresStore
// satisfies it.
type JobResults interface {
	PushJobResult(ctx context.Context, result steer.JobResult) error
	EndedJobs(ctx context.Context, identityID string, limit int) ([]steer.EndedJob, error)
}

// DelegationDelivery brings what workers did to the person: a finished or failed worker's report is
// queued, and the job's answer is woken when every worker of it is done.
type DelegationDelivery struct {
	Results JobResults
	// Recorder keeps a stopped worker's record, which wakes no answer.
	Recorder ConversationRecorder
	// Resume starts the answer to an ended job in its conversation. False means the conversation is
	// busy or waits for the person: the job is tried again.
	Resume func(ctx context.Context, identityID, conversationID, fanoutKey string) (bool, error)
	// Asked shows a parked worker's question where its conversation is, for a channel that shows one
	// only when told (Telegram): the cockpit lists it by itself. Nil shows nothing.
	Asked func(ctx context.Context, identityID, conversationID, pauseToken string)
}

// Queue leaves a worker's report for its job's answer.
func (d *DelegationDelivery) Queue(ctx context.Context, identityID, deliveryKey string, payload DelegationPayload, report ChildReport) error {
	if d == nil || d.Results == nil {
		return errors.New("swarm: delegation delivery has no result queue configured")
	}
	result, err := WorkerResult(identityID, deliveryKey, payload, report)
	if err != nil {
		return err
	}
	return d.Results.PushJobResult(ctx, result)
}

// WorkerResult is a worker's report as its job's answer finds it.
func WorkerResult(identityID, deliveryKey string, payload DelegationPayload, report ChildReport) (steer.JobResult, error) {
	report.Title, report.Goal, report.GoalIndex = payload.Title, payload.Goal, payload.GoalIndex
	body, err := marshalReports([]ChildReport{report})
	if err != nil {
		return steer.JobResult{}, fmt.Errorf("delegation report marshal: %w", err)
	}
	return steer.JobResult{
		IdentityID: identityID, ConversationID: payload.ConversationID,
		FanoutKey: payload.FanoutKey, DeliveryKey: deliveryKey, Body: body,
	}, nil
}

// ExpiredQuestion is the report of a worker whose question nobody answered in time: a part of its job
// that did not work.
func ExpiredQuestion(identityID, jobID string, payload map[string]any, cause string) (steer.JobResult, error) {
	p, err := delegationPayloadFromMap(payload)
	if err != nil {
		return steer.JobResult{}, err
	}
	return WorkerResult(identityID, terminalDeliveryKey(jobID), p, ChildReport{Status: StatusFailed, Error: cause, Files: p.deliveredBefore()})
}

// RecordStopped writes that a worker was stopped where the model reads it.
func (d *DelegationDelivery) RecordStopped(ctx context.Context, deliveryKey string, payload DelegationPayload) error {
	if d == nil || d.Recorder == nil {
		return errors.New("swarm: delegation delivery has no conversation recorder configured")
	}
	return d.Recorder.AppendAssistantTurn(ctx, payload.ConversationID, deliveryKey,
		fmt.Sprintf("[Background job %q, stopped by the person: %q. Do not send it out again unless they ask.]", payload.Title, payload.Goal))
}

// WakeEndedJobs starts the answer of each of the person's ended jobs. It returns how many are
// ended, answered or still waiting for their conversation: a conversation lets go of its thread,
// its review or a live-run slot without telling anyone, so the caller keeps looking while any waits.
func (d *DelegationDelivery) WakeEndedJobs(ctx context.Context, identityID string, limit int) (int, error) {
	if d == nil || d.Resume == nil || d.Results == nil {
		return 0, nil
	}
	jobs, err := d.Results.EndedJobs(ctx, identityID, limit)
	if err != nil {
		return 0, err
	}
	var failures []error
	for _, job := range jobs {
		if _, err := d.Resume(ctx, identityID, job.ConversationID, job.FanoutKey); err != nil {
			failures = append(failures, fmt.Errorf("wake an ended job: %w", err))
		}
	}
	return len(jobs), errors.Join(failures...)
}
