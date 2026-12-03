package handlers

// agentjob_consent.go holds a scheduled agent_job to its task's consent (spec
// docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md, §A run and
// §Settlement): the run loads the consent before its first model call and puts it on the context
// the gateway reads, and a run in which any call was refused settles failed, naming each one.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/agent"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/gateway"
)

// TaskConsents is the consent seam a scheduled agent_job needs: what its task was approved to
// call, and the record of each call a run was refused against it. cmd/aura adapts *cron.Store.
type TaskConsents interface {
	TaskConsent(ctx context.Context, taskID string) ([]consent.Subject, error)
	RecordRefusals(ctx context.Context, taskID, runID string, refused []ConsentRefusal) error
}

// ConsentRefusal is one call a run was refused against its consent: the refusal code
// (gateway.IsConsentRefusal), and the subject with the recipients or domains it would have
// reached. The code tells a recipient or domain refusal whose arguments could not be read, which
// names none, from a subject the consent does not list.
type ConsentRefusal struct {
	Code string
	consent.Subject
}

// errAgentJobNoConsent is the fail-closed case of a composition root that wired no consent
// source: a run with no consent to hold it to does not run.
var errAgentJobNoConsent = errors.New("agent_job: no consent source configured")

// refusalRecordTimeout bounds the write of a run's refusals, which runs on a detached context:
// the run's own may have just expired.
const refusalRecordTimeout = 5 * time.Second

// withConsent loads the task's consent and puts it on ctx. A load error fails the run.
func (h AgentJobHandler) withConsent(ctx context.Context, job Job) (context.Context, error) {
	if h.Deps.Consents == nil {
		return nil, errAgentJobNoConsent
	}
	subjects, err := h.Deps.Consents.TaskConsent(ctx, job.TaskID)
	if err != nil {
		return nil, fmt.Errorf("agent_job: load the task's consent: %w", err)
	}
	return gateway.WithTaskConsent(ctx, consent.Consent{TaskID: job.TaskID, RunID: job.RunID, Subjects: subjects}), nil
}

// refusedCall is one call of a run the gateway or a tool's own review refused, with the
// recipients a send, or the domain a fetch, refused against the consent would have reached.
type refusedCall struct {
	code       string
	tool       string
	action     string
	recipients []string
	domains    []string
}

// refusedCallOf reads a refused call from its end event; ok is false for any other event. ctx is
// the run's, which carries its consent.
func (h AgentJobHandler) refusedCallOf(ctx context.Context, inv *agent.ToolInvocation) (refusedCall, bool) {
	if inv == nil || inv.Event != agent.ToolInvocationEnd || !inv.Refused {
		return refusedCall{}, false
	}
	call := refusedCall{code: inv.RefusalCode, tool: inv.ToolName}
	if call.code == "" {
		call.code = "refused"
	}
	if h.Deps.Registry != nil {
		if tool, ok := h.Deps.Registry.Get(inv.ToolName); ok {
			spec, raw := tool.Spec(), json.RawMessage(inv.Arguments)
			call.tool, call.action = gateway.ConsentSubject(spec, raw)
			if gateway.IsConsentRefusal(call.code) {
				var recipients []string
				recipients, call.domains = gateway.OutsideConsent(ctx, spec, raw)
				call.recipients = safeRecipients(recipients)
			}
		}
	}
	if inv.RefusedDomain != "" {
		call.domains = []string{inv.RefusedDomain}
	}
	return call, true
}

// safeRecipients keeps the refused recipients that can be shown: the model wrote them, and they
// reach the run's report and its task's consent log. The refusal stands for every one dropped.
func safeRecipients(recipients []string) []string {
	var out []string
	for _, r := range recipients {
		if consent.SafeRecipient(r) {
			out = append(out, r)
		}
	}
	return out
}

func (c refusedCall) String() string {
	if c.action == "" {
		return c.code + ": " + c.tool
	}
	return c.code + ": " + c.tool + " " + c.action
}

// refusedCallsError fails a run in which calls were refused, naming each one. It never wraps
// the run's own error, so a refusal followed by a transient model error is not retried: the
// dispatcher re-arms only a failure that says it may (RetryableBeforeEffects). That hides a
// shutdown's cancellation too: a run cut by a restart after a refusal settles failed, not
// interrupted, because its refusal already decided it.
type refusedCallsError struct {
	calls []refusedCall
	cause error
}

func (e refusedCallsError) Error() string {
	names := make([]string, len(e.calls))
	for i, c := range e.calls {
		names[i] = c.String()
	}
	text := "refused calls: " + strings.Join(names, "; ")
	if e.cause != nil {
		text += "; then " + e.cause.Error()
	}
	return text
}

// settleRefused is the run's error once it has ended: err, unless calls were refused, in which
// case the run fails naming them, and the refusals against the consent are recorded.
func (h AgentJobHandler) settleRefused(ctx context.Context, job Job, refused []refusedCall, err error) error {
	if len(refused) == 0 {
		return err
	}
	h.recordRefusals(ctx, job, refused)
	return refusedCallsError{calls: refused, cause: err}
}

// recordRefusals writes a `refused` event for each call refused against the consent. A failed
// write is logged: the run already fails naming every refusal, so its last error keeps them.
func (h AgentJobHandler) recordRefusals(ctx context.Context, job Job, refused []refusedCall) {
	var refusals []ConsentRefusal
	for _, c := range refused {
		if gateway.IsConsentRefusal(c.code) {
			refusals = append(refusals, ConsentRefusal{Code: c.code, Tool: c.tool, Action: c.action,
				Recipients: c.recipients, Domains: c.domains})
		}
	}
	if len(refusals) == 0 {
		return
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refusalRecordTimeout)
	defer cancel()
	if err := h.Deps.Consents.RecordRefusals(writeCtx, job.TaskID, job.RunID, refusals); err != nil {
		slog.Warn("agent_job.consent.refusals_not_recorded", "task", job.TaskID, "run", job.RunID, "err", err)
	}
}
