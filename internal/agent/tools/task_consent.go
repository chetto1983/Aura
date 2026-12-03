package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/scoring"
)

// An agent_job is born from a trial: the model does the work once in the chat, then schedules it
// naming the destructive actions its runs will take; everything else runs freely. The operator
// approves that list on the task's own card, each subject marked ✓ when this conversation's last
// 24 hours ran it, and the accept creates the task with its consent in one transaction
// (docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md).

// TrialEvidence reads what a conversation's chat trial ran since a time: its calls that ended ok
// and the message drafts the operator resolved, never a scheduled run's rows.
type TrialEvidence interface {
	TrialEvidence(ctx context.Context, conversationID string, since time.Time) ([]consent.Evidence, error)
}

// trialWindow is how far back a card looks for the trial that marks a subject ✓.
const trialWindow = 24 * time.Hour

// consentField is the top-level argument an accepted card adds to the model's call. The schema
// does not offer it, and Execute reads it only from a call the operator accepted.
const consentField = "consent"

var errAgentJobNeedsCard = &OperatorRequiredError{Tool: "task", What: "schedule (an agent_job is scheduled from its approval card)"}

// ReviewCall is the task tool's own review: a cancel of a task another conversation scheduled
// (task_cancel.go), and every agent_job schedule. Any other call needs no card.
func (t *TaskTool) ReviewCall(ctx context.Context, raw json.RawMessage) (CallReview, error) {
	var a taskArgs
	if t.Store == nil || json.Unmarshal(raw, &a) != nil {
		return CallReview{}, nil
	}
	switch {
	case a.Action == "cancel":
		return t.reviewCancel(ctx, raw, a)
	case a.Action == "schedule" && a.Kind == "agent_job":
		return t.reviewAgentJob(ctx, raw, a)
	default:
		return CallReview{}, nil
	}
}

// agentJob is a validated agent_job schedule: its grammar, first fire and delivery.
type agentJob struct {
	args     taskArgs
	spec     resolvedSpec
	next     time.Time
	delivery deliveryPlan
}

// prepareAgentJob validates an agent_job schedule as the review and Execute both read it. A
// delivery directive comes back before anything else, so the model relays it and calls again.
func (t *TaskTool) prepareAgentJob(ctx context.Context, a taskArgs, raw json.RawMessage) (agentJob, *ToolResult, error) {
	if err := validateSchedule(a); err != nil {
		return agentJob{}, nil, refuseSchedule(err, raw)
	}
	if a.ScheduleKind == "at" && strings.TrimSpace(a.At) == "" {
		return agentJob{}, nil, refuseSchedule(errScheduleAtMissing, raw)
	}
	if strings.TrimSpace(a.TZ) == "" {
		a.TZ = t.scheduleZone(ctx)
	}
	spec, next, err := t.resolveSchedule(a)
	if err != nil {
		return agentJob{}, nil, refuseResolve(a, err, raw)
	}
	plan, directive, err := t.resolveDelivery(ctx, &a)
	if err != nil || directive != nil {
		return agentJob{}, directive, err
	}
	return agentJob{args: a, spec: spec, next: next, delivery: plan}, nil, nil
}

// reviewAgentJob parks an agent_job behind its consent card. A failed validation is an error, so
// the call is refused with words the model can act on; a delivery directive needs no card.
func (t *TaskTool) reviewAgentJob(ctx context.Context, raw json.RawMessage, a taskArgs) (CallReview, error) {
	job, directive, err := t.prepareAgentJob(ctx, a, raw)
	if err != nil || directive != nil {
		return CallReview{}, err
	}
	if err := checkGoalFits(job.args.Payload); err != nil {
		return CallReview{}, err
	}
	declared, err := t.declaredSubjects(a.Tools)
	if err != nil {
		return CallReview{}, err
	}
	subjects := consent.Mark(declared, t.trialEvidence(ctx))
	if err := t.requireBindings(subjects); err != nil {
		return CallReview{}, err
	}
	executeArgs, err := withConsent(raw, subjects)
	if err != nil {
		return CallReview{}, err
	}
	digest := CallFingerprint(executeArgs)
	question := consentQuestion(job, subjects, digest)
	card, ok := approvaltext.LineCard(approvaltext.ScheduledConsentKey, question, digest)
	if !ok {
		return CallReview{}, errors.New("task schedule: the agent_job's approval card cannot be shown (its goal or tool list is too long for one card). " +
			"Shorten the goal or the tools list and call it again. Nothing was scheduled")
	}
	return CallReview{
		Needed: true, Question: question, Presentation: card, ExecuteArgs: executeArgs, Binding: digest,
		RanNote: "with the destructive actions the operator approved on its card",
	}, nil
}

// trialEvidence reads this conversation's last 24 hours. The marks inform the operator and never
// gate the schedule, so a read that fails marks every subject ⚠, and never ✓.
func (t *TaskTool) trialEvidence(ctx context.Context) []consent.Evidence {
	conversation := callerConversationID(ctx)
	if t.Evidence == nil || conversation == "" {
		return nil
	}
	evidence, err := t.Evidence.TrialEvidence(ctx, conversation, time.Now().Add(-trialWindow))
	if err != nil {
		slog.Warn("task: trial evidence unreadable; every subject is shown untried", "error_type", errorType(err))
		return nil
	}
	return evidence
}

// withConsent is the call the accept runs: the model's arguments plus the top-level consent. A
// key the model wrote that reads as `consent` in any letter case is dropped, so Go's
// case-insensitive decoding can only ever read the card's.
func withConsent(raw json.RawMessage, subjects []consent.Subject) (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, errors.New("task schedule: the arguments are not a JSON object. Nothing was scheduled")
	}
	for key := range fields {
		if strings.EqualFold(key, consentField) {
			delete(fields, key)
		}
	}
	if subjects == nil {
		subjects = []consent.Subject{}
	}
	encoded, err := json.Marshal(subjects)
	if err != nil {
		return nil, fmt.Errorf("task schedule: encode the consent: %w", err)
	}
	fields[consentField] = encoded
	return json.Marshal(fields)
}

// scheduleAgentJob creates an agent_job, only on the operator's accept of exactly the call its
// card built: the accept authorizes these arguments and binds them to the card's digest. The
// consent is read only from that call; a headless run, a delegated worker and a call the model
// wrote itself are refused.
func (t *TaskTool) scheduleAgentJob(ctx context.Context, a taskArgs, raw json.RawMessage) (ToolResult, error) {
	job, directive, err := t.prepareAgentJob(ctx, a, raw)
	if err != nil {
		return ToolResult{}, err
	}
	if directive != nil {
		return *directive, nil
	}
	call, ok := ApprovedCallFor(ctx)
	if !ok || !call.Authorizes("task", raw) || call.Binding == "" || call.Binding != CallFingerprint(raw) {
		return ToolResult{}, errAgentJobNeedsCard
	}
	subjects, err := approvedConsent(raw)
	if err != nil {
		return ToolResult{}, err
	}
	a = job.args
	created, err := t.Store.CreateScheduledTask(ctx, CreateTaskInput{
		Kind: a.Kind, ScheduleKind: job.spec.ScheduleKind, CronExpr: job.spec.CronExpr, EveryMinutes: job.spec.EveryMinutes,
		RunAt: job.spec.RunAt, TZ: job.spec.TZ, Payload: payloadJSON(a.Payload), StepBudget: a.StepBudget,
		NotifyRoute: a.Notify, Status: "active", NextRunAt: job.next,
		OriginConversationID: callerConversationID(ctx), OriginToolCallID: ToolCallIDFromContext(ctx),
		TelegramRecipients: TelegramRecipientIDs(job.delivery.Recipients),
		Consent:            subjects, ConsentSource: call.PauseToken, ConsentGrantedBy: call.OperatorID,
	})
	if err != nil {
		return ToolResult{}, fmt.Errorf("task schedule: %w", err)
	}
	tier := scoring.ComputeTaskTier(scoring.TaskArgs{Kind: a.Kind, ScheduleKind: a.ScheduleKind, Payload: a.Payload})
	return scheduledResult(created.ID, a.Kind, job.spec, tier, job.next, job.delivery.Note), nil
}

// approvedConsent reads the consent an accepted card carries. Its subjects are what the operator
// saw: nothing is re-read or widened at the accept. A card whose runs take no destructive action
// carries an empty list, never a missing or null one.
func approvedConsent(raw json.RawMessage) ([]consent.Subject, error) {
	var fields map[string]json.RawMessage
	var subjects []consent.Subject
	if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(fields[consentField], &subjects) != nil || subjects == nil {
		return nil, errors.New("task schedule: the approved card carries no consent, so nothing was scheduled. Call it again")
	}
	return subjects, nil
}

// scheduledResult is what the model reads once a task is created.
func scheduledResult(id, kind string, spec resolvedSpec, tier scoring.RiskTier, next time.Time, note string) ToolResult {
	var b strings.Builder
	fmt.Fprintf(&b, "scheduled task %s (kind=%s, %s, risk=%s, status=active)", id, kind, spec.summary(), tier)
	if !next.IsZero() {
		fmt.Fprintf(&b, "\nNext run at %s.", next.UTC().Format(time.RFC3339))
	}
	if note != "" {
		b.WriteString("\n" + note)
	}
	s := b.String()
	return ToolResult{Preview: s, Bytes: len(s)}
}
