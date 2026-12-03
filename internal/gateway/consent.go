package gateway

// consent.go holds a scheduled agent_job's consent (spec
// docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md, §A run, amended
// 2026-12-03): a run's destructive call runs only if the operator approved its subject on the
// task's card, and a send only to the recipients the card showed. Every other call is not held
// to the consent. The check runs first in Decide, before the profile shortcut, so it holds on
// every profile.

import (
	"context"
	"encoding/json"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/consent"
	"github.com/chetto1983/aura/internal/obs"
	"github.com/chetto1983/aura/internal/scoring"
)

// WithTaskConsent puts a scheduled run's consent on ctx, where the gateway reads it
// (consent.WithContext). An empty one refuses every destructive call.
func WithTaskConsent(ctx context.Context, c consent.Consent) context.Context {
	return consent.WithContext(ctx, c)
}

// boundByConsent reports whether a run's consent is checked for a call: its tier is Destructive,
// the call the chat would stop and ask a person about. Every other call runs as it would with no
// consent. A multiplexed call whose arguments cannot be read has no action to decide on, and is
// bound: fail closed. An empty action is read, and graded as its classifier grades it. That leaves
// swarm_spawn (multiplexed, no action field) unbound, which is safe only because an agent_job's
// registry has no swarm_spawn (handlers.childRegistry, pinned by the handlers package's
// TestChildRegistryDropsSwarmKeepsAskUser): a delegated worker would lose the run's consent context.
func boundByConsent(spec tools.Spec, raw json.RawMessage) bool {
	if _, multiplexed := multiplexedClassifiers[spec.Name]; multiplexed {
		var a struct {
			Action string `json:"action"`
		}
		if json.Unmarshal(raw, &a) != nil {
			return true
		}
	}
	return classify(spec, raw) == scoring.Destructive
}

// DeclaredBound reports whether a (tool, action) declared on an agent_job's card will be held to
// its consent in a run: the task tool's seam onto the gateway's tier, which it cannot import
// (gateway imports tools). The declaration carries no arguments, so where the arguments and not
// the action decide the tier (task schedule, scored from its kind and payload) the tier cannot be
// decided and the subject is kept as bound: fail closed.
func DeclaredBound(spec tools.Spec, action string) bool {
	if spec.Name == "task" && taskScoredActions[action] {
		return true
	}
	raw := json.RawMessage(`{}`)
	if action != "" {
		raw, _ = json.Marshal(map[string]string{"action": action})
	}
	return boundByConsent(spec, raw)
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

// consentCheck is what a run's consent says of one call: whether the call is held to it, whether
// its subject is listed, and the recipients a send names that the subject does not bind (every
// one, for an unlisted subject). Decide and Review read it once per call (readConsent) and hand
// it to each step.
type consentCheck struct {
	// bound is false outside a scheduled run and for a call whose tier is not Destructive: there
	// is no consent to hold the call to.
	bound   bool
	subject grantSubject
	listed  bool
	outside []string
	// err is set when a send's recipients cannot be read, or it names nobody.
	err error
}

// readConsent checks a call against the consent of the run ctx belongs to; outside a run, and for
// a call the consent does not bind, it is the zero check, which covers nothing.
func readConsent(ctx context.Context, spec tools.Spec, raw json.RawMessage) consentCheck {
	c, ok := consent.FromContext(ctx)
	if !ok || !boundByConsent(spec, raw) {
		return consentCheck{}
	}
	check := consentCheck{bound: true, subject: subjectFor(spec, raw)}
	var bound consent.Subject
	bound, check.listed = c.Find(check.subject.Tool, check.subject.Action)
	check.outside, check.err = consent.RecipientsOutside(tools.ConsentTarget(spec), bound, raw)
	return check
}

// covers reports whether a run's consent covers the call: it is bound, its subject is listed and
// the subject binds every recipient a send names.
func (k consentCheck) covers() bool {
	return k.bound && k.listed && k.err == nil && len(k.outside) == 0
}

// decideConsent refuses a run's destructive call its consent does not cover: a subject it does not
// list, and a send to a recipient its subject does not bind. A covered call is not handled here:
// needFor lets it through with no card, and a covered send skips the draft claim
// (decideReviewedMessage).
func (g *Gateway) decideConsent(ctx context.Context, spec tools.Spec, raw json.RawMessage, key ReservationKey, check consentCheck) (Verdict, bool) {
	if !check.bound {
		return Verdict{}, false
	}
	name := "`" + check.subject.String() + "`"
	switch {
	case !check.listed:
		return g.refuseAgainstConsent(ctx, spec, raw, key, RefusalOutsideConsent,
			name+" is not in this scheduled task's consent: it was not run. Report it; do not retry."), true
	case check.err != nil:
		return g.refuseAgainstConsent(ctx, spec, raw, key, RefusalRecipient,
			name+" was not run: its recipients could not be checked against this scheduled task's approved recipients ("+
				check.err.Error()+"). Report it; do not retry."), true
	case len(check.outside) > 0:
		return g.refuseAgainstConsent(ctx, spec, raw, key, RefusalRecipient,
			"`"+strings.Join(check.outside, "`, `")+"` is not among this scheduled task's approved recipients: "+
				name+" was not run. Report it; do not retry."), true
	}
	return Verdict{}, false
}

// refuseAgainstConsent is a run's refusal against its consent, recorded and counted by its code.
// A nil gateway still refuses; it has no ledger or counter to record it in, and serve always
// wires one.
func (g *Gateway) refuseAgainstConsent(ctx context.Context, spec tools.Spec, raw json.RawMessage, key ReservationKey, code, reason string) Verdict {
	tier := classify(spec, raw)
	if g != nil {
		g.recordDenyFact(ctx, spec, key, tier, reason, map[string]any{"reason": code})
		g.consentRefusals.Add(ctx, 1, metric.WithAttributes(attribute.String(
			string(obs.AttributeOutcome), obs.NormalizeAttribute(obs.AttributeOutcome, code))))
	}
	return Verdict{Decision: Deny, Tier: tier, Reason: reason, Refusal: true, RefusalCode: code}
}

// ConsentSubject is the (tool, action) a run's consent is checked on for a call, so a refused call
// is recorded under the subject the check refused.
func ConsentSubject(spec tools.Spec, raw json.RawMessage) (tool, action string) {
	s := subjectFor(spec, raw)
	return s.Tool, s.Action
}

// OutsideConsent names the canonical recipients a run's send reaches that its consent does not
// bind, so a refused send is reported and recorded by whom it would have reached. It is nil with
// no consent on ctx, for a call the consent does not bind, and for a send whose recipients cannot
// be read.
func OutsideConsent(ctx context.Context, spec tools.Spec, raw json.RawMessage) []string {
	check := readConsent(ctx, spec, raw)
	if check.err != nil {
		return nil
	}
	return check.outside
}

// IsConsentRefusal reports whether a refusal code is one against a run's consent, which the run
// records in its task's consent log.
func IsConsentRefusal(code string) bool {
	return code == RefusalOutsideConsent || code == RefusalRecipient
}
