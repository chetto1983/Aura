package gateway

// consent.go holds a scheduled agent_job's consent (spec
// docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md, §A run): a run may
// call only the subjects the operator approved on its task's card. The check runs first in
// Decide, before the profile shortcut, so it holds on every profile.

import (
	"context"
	"encoding/json"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/obs"
)

type taskConsentKey struct{}

// WithTaskConsent puts a scheduled run's consent on ctx. Every agent_job run carries one, and an
// empty one refuses every call but tool_search. No model field can set this context value.
func WithTaskConsent(ctx context.Context, c consent.Consent) context.Context {
	return context.WithValue(ctx, taskConsentKey{}, c)
}

func taskConsent(ctx context.Context) (consent.Consent, bool) {
	c, ok := ctx.Value(taskConsentKey{}).(consent.Consent)
	return c, ok
}

// consentRefusals is the process-wide counter every New gateway counts on.
var consentRefusals = newConsentRefusals(otel.Meter("github.com/chetto1983/aura/internal/gateway"))

// newConsentRefusals builds the consent-refusal counter on meter; a test hands its own.
func newConsentRefusals(meter metric.Meter) metric.Int64Counter {
	descriptor := obs.MustDescriptor(obs.SchedulerConsentRefusalsID)
	counter, err := meter.Int64Counter(
		descriptor.Name, metric.WithDescription(descriptor.Description), metric.WithUnit(descriptor.Unit))
	if err != nil {
		panic(err)
	}
	return counter
}

// decideConsent refuses a run's call whose subject its consent does not list. A call the
// consent lists is not handled here: the message review still refuses a listed send, and
// needFor lets any other listed call through with no card (consentAllows).
func (g *Gateway) decideConsent(ctx context.Context, spec tools.Spec, raw json.RawMessage, key ReservationKey) (Verdict, bool) {
	c, ok := taskConsent(ctx)
	if !ok || tools.IsLoader(spec.Name) {
		return Verdict{}, false
	}
	subject := subjectFor(spec, raw)
	if _, listed := c.Find(subject.Tool, subject.Action); listed {
		return Verdict{}, false
	}
	tier := classify(spec, raw)
	reason := "`" + subject.String() + "` is not in this scheduled task's consent: it was not run. Report it; do not retry."
	// A nil gateway still refuses; it has no ledger or counter to record it in, and serve always
	// wires one.
	if g != nil {
		g.recordDenyFact(ctx, spec, key, tier, reason, map[string]any{"reason": RefusalOutsideConsent})
		g.consentRefusals.Add(ctx, 1, metric.WithAttributes(attribute.String(
			string(obs.AttributeOutcome), obs.NormalizeAttribute(obs.AttributeOutcome, RefusalOutsideConsent))))
	}
	return Verdict{Decision: Deny, Tier: tier, Reason: reason, Refusal: true, RefusalCode: RefusalOutsideConsent}, true
}

// ConsentSubject is the (tool, action) a run's consent is checked on for a call, so a refused call
// is recorded under the subject the check refused.
func ConsentSubject(spec tools.Spec, raw json.RawMessage) (tool, action string) {
	s := subjectFor(spec, raw)
	return s.Tool, s.Action
}

// IsConsentRefusal reports whether a refusal code is one against a run's consent, which the run
// records in its task's consent log.
func IsConsentRefusal(code string) bool { return code == RefusalOutsideConsent }

// consentAllows reports whether a run's consent answers for this call: its subject is listed,
// and it is not an outbound subject, whose recipients no check binds yet, so a listed send keeps
// the path it had before the consent.
func consentAllows(ctx context.Context, spec tools.Spec, subject grantSubject) bool {
	c, ok := taskConsent(ctx)
	if !ok {
		return false
	}
	if _, listed := c.Find(subject.Tool, subject.Action); !listed {
		return false
	}
	return tools.ConsentDestination(spec) != consent.Outbound
}
