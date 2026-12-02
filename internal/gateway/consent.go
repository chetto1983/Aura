package gateway

// consent.go holds a scheduled agent_job's consent (spec
// docs/superpowers/specs/2026-12-01-scheduled-task-trial-consent-design.md, §A run): a run may
// call only the subjects the operator approved on its task's card. The check runs first in
// Decide, before the profile shortcut, so it holds on every profile.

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

// consentCheck is what a run's consent says of one call: whether its subject is listed, and the
// recipients it names that the subject does not bind (every one, for an unlisted subject).
type consentCheck struct {
	subject grantSubject
	listed  bool
	outside []string
	// err is set when the call's recipients cannot be read, or a send names nobody.
	err error
}

func checkConsent(c consent.Consent, spec tools.Spec, raw json.RawMessage) consentCheck {
	check := consentCheck{subject: subjectFor(spec, raw)}
	var bound consent.Subject
	bound, check.listed = c.Find(check.subject.Tool, check.subject.Action)
	check.outside, check.err = consent.RecipientsOutside(tools.ConsentTarget(spec), bound, raw)
	return check
}

func (k consentCheck) covers() bool { return k.listed && k.err == nil && len(k.outside) == 0 }

// decideConsent refuses a run's call its consent does not cover: a subject it does not list, and
// an outbound call to a recipient its subject does not bind. A covered call is not handled here:
// needFor lets it through with no card (consentAllows), and a covered send skips the draft claim
// (decideReviewedMessage).
func (g *Gateway) decideConsent(ctx context.Context, spec tools.Spec, raw json.RawMessage, key ReservationKey) (Verdict, bool) {
	c, ok := taskConsent(ctx)
	if !ok || tools.IsLoader(spec.Name) {
		return Verdict{}, false
	}
	check := checkConsent(c, spec, raw)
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

// RecipientsOutsideConsent names the canonical recipients of a run's outbound call that its
// consent does not bind, so a refused send is reported and recorded by whom it would have reached.
// It is nil with no consent on ctx, for a call that is not outbound, and for one whose recipients
// cannot be read.
func RecipientsOutsideConsent(ctx context.Context, spec tools.Spec, raw json.RawMessage) []string {
	c, ok := taskConsent(ctx)
	if !ok {
		return nil
	}
	check := checkConsent(c, spec, raw)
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

// consentAllows reports whether a run's consent covers this call: its subject is listed and, for
// an outbound call, its subject binds every recipient the call names.
func consentAllows(ctx context.Context, spec tools.Spec, raw json.RawMessage) bool {
	c, ok := taskConsent(ctx)
	return ok && checkConsent(c, spec, raw).covers()
}
