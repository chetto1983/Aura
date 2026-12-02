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

// WithTaskConsent puts a scheduled run's consent on ctx, where the gateway and the fetcher's
// redirect hops read it (consent.WithContext). An empty one refuses every call but tool_search.
func WithTaskConsent(ctx context.Context, c consent.Consent) context.Context {
	return consent.WithContext(ctx, c)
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
// recipients or the domain it reaches that the subject does not bind (every one, for an unlisted
// subject).
type consentCheck struct {
	subject grantSubject
	listed  bool
	// code is the refusal a call outside its subject's binding gets: RefusalDomain for an egress
	// call, RefusalRecipient for any other.
	code    string
	outside []string
	// err is set when the call's recipients or URL cannot be read, or a send names nobody.
	err error
}

func checkConsent(c consent.Consent, spec tools.Spec, raw json.RawMessage) consentCheck {
	check := consentCheck{subject: subjectFor(spec, raw), code: RefusalRecipient}
	var bound consent.Subject
	bound, check.listed = c.Find(check.subject.Tool, check.subject.Action)
	target := tools.ConsentTarget(spec)
	if tools.ConsentDestination(spec) == consent.Egress {
		check.code = RefusalDomain
		check.outside, check.err = consent.DomainsOutside(target, bound, raw)
		return check
	}
	check.outside, check.err = consent.RecipientsOutside(target, bound, raw)
	return check
}

// boundBy names what a refusal code binds, in the model's refusal reason.
var boundBy = map[string]string{RefusalRecipient: "recipients", RefusalDomain: "domains"}

func (k consentCheck) covers() bool { return k.listed && k.err == nil && len(k.outside) == 0 }

// decideConsent refuses a run's call its consent does not cover: a subject it does not list, and
// an outbound call to a recipient its subject does not bind. A covered call is not handled here:
// needFor lets it through with no card (consentAllows), and a covered send skips the draft claim
// (decideReviewedMessage).
func (g *Gateway) decideConsent(ctx context.Context, spec tools.Spec, raw json.RawMessage, key ReservationKey) (Verdict, bool) {
	c, ok := consent.FromContext(ctx)
	if !ok || tools.IsLoader(spec.Name) {
		return Verdict{}, false
	}
	check := checkConsent(c, spec, raw)
	name := "`" + check.subject.String() + "`"
	bound := boundBy[check.code]
	switch {
	case !check.listed:
		return g.refuseAgainstConsent(ctx, spec, raw, key, RefusalOutsideConsent,
			name+" is not in this scheduled task's consent: it was not run. Report it; do not retry."), true
	case check.err != nil:
		return g.refuseAgainstConsent(ctx, spec, raw, key, check.code,
			name+" was not run: its "+bound+" could not be checked against this scheduled task's approved "+bound+" ("+
				check.err.Error()+"). Report it; do not retry."), true
	case len(check.outside) > 0:
		return g.refuseAgainstConsent(ctx, spec, raw, key, check.code,
			"`"+strings.Join(check.outside, "`, `")+"` is not among this scheduled task's approved "+bound+": "+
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

// RecordHopRefusal records a run's fetch the fetcher refused at a hop its consent does not bind
// (consent.DomainRefusal), as decideConsent records a call it refuses: the deny fact and the
// `domain` count. The gateway allowed the call itself, so nothing else records it.
func (g *Gateway) RecordHopRefusal(ctx context.Context, spec tools.Spec, raw json.RawMessage, key ReservationKey, reason string) {
	g.refuseAgainstConsent(ctx, spec, raw, key, RefusalDomain, reason)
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
	return outsideConsent(ctx, spec, raw, RefusalRecipient)
}

// DomainsOutsideConsent names the registrable domain of a run's egress call that its consent does
// not bind, so a refused fetch is recorded by where it would have gone. It is nil with no consent
// on ctx, for a call that is not egress, and for one whose URL cannot be read.
func DomainsOutsideConsent(ctx context.Context, spec tools.Spec, raw json.RawMessage) []string {
	return outsideConsent(ctx, spec, raw, RefusalDomain)
}

func outsideConsent(ctx context.Context, spec tools.Spec, raw json.RawMessage, code string) []string {
	c, ok := consent.FromContext(ctx)
	if !ok {
		return nil
	}
	check := checkConsent(c, spec, raw)
	if check.err != nil || check.code != code {
		return nil
	}
	return check.outside
}

// IsConsentRefusal reports whether a refusal code is one against a run's consent, which the run
// records in its task's consent log.
func IsConsentRefusal(code string) bool {
	return code == RefusalOutsideConsent || code == RefusalRecipient || code == RefusalDomain
}

// consentAllows reports whether a run's consent covers this call: its subject is listed and it
// binds every recipient an outbound call names, or the domain an egress call reaches.
func consentAllows(ctx context.Context, spec tools.Spec, raw json.RawMessage) bool {
	c, ok := consent.FromContext(ctx)
	return ok && checkConsent(c, spec, raw).covers()
}
