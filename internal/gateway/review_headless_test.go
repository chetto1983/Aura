package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
)

// The runs nobody is on (spec 2026-11-29-approvals-without-a-person-design.md).

func headlessContext() context.Context {
	return identityctx.WithIdentityID(context.Background(), testIdentity)
}

func grantedFor(spec tools.Spec, args json.RawMessage) *fakeGrants {
	grants := newFakeGrants()
	subject := subjectFor(spec, args)
	grants.add(testIdentity, subject.Tool, subject.Action)
	return grants
}

// unattended decides one call on a fresh hardened gateway and returns what it reserved.
func unattended(t *testing.T, ctx context.Context, setup func(*Gateway), spec tools.Spec, args json.RawMessage) (Verdict, *fakeStore) {
	t.Helper()
	store := &fakeStore{}
	g := New(config.ProfileSingleUserHardened, store)
	if setup != nil {
		setup(g)
	}
	v, err := g.Decide(ctx, spec, args, testKey())
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	return v, store
}

func assertDenied(t *testing.T, v Verdict, store *fakeStore) {
	t.Helper()
	if v.Decision != Deny || !v.Refusal {
		t.Fatalf("verdict = %+v, want a refusal", v)
	}
	if n := len(store.reserves()); n != 0 {
		t.Fatalf("%d reservations on a refused call", n)
	}
	assertDenyFactReason(t, store, "no_approver")
}

func TestHeadlessAlwaysGrantAllows(t *testing.T) {
	t.Parallel()
	v, store := unattended(t, headlessContext(),
		func(g *Gateway) { g.SetGrantStore(grantedFor(gatedSpec(), obsoleteSkillArgs)) }, gatedSpec(), obsoleteSkillArgs)
	if v.Decision != Allow || v.Scope != ScopeAlways || v.OperatorID != testIdentity {
		t.Fatalf("verdict = %+v, want the always grant", v)
	}
	if n := len(store.reserves()); n != 1 {
		t.Fatalf("%d reservations, want one", n)
	}
}

func TestHeadlessWithoutAGrantStaysDenied(t *testing.T) {
	t.Parallel()
	v, store := unattended(t, headlessContext(),
		func(g *Gateway) { g.SetGrantStore(newFakeGrants()) }, gatedSpec(), obsoleteSkillArgs)
	assertDenied(t, v, store)
}

// A job's ledger key is its origin conversation, so a session answer read here would reach
// every later job.
func TestHeadlessNeverReadsASessionGrant(t *testing.T) {
	t.Parallel()
	v, store := unattended(t, headlessContext(), func(g *Gateway) {
		g.approvals.GrantSession(testKey().ConversationID, subjectFor(gatedSpec(), obsoleteSkillArgs),
			ResolvedApproval{Approved: true, OperatorID: "op-session"})
	}, gatedSpec(), obsoleteSkillArgs)
	assertDenied(t, v, store)
}

func TestHeadlessWithoutAnIdentityReadsNoGrant(t *testing.T) {
	t.Parallel()
	v, store := unattended(t, context.Background(),
		func(g *Gateway) { g.SetGrantStore(grantedFor(gatedSpec(), obsoleteSkillArgs)) }, gatedSpec(), obsoleteSkillArgs)
	assertDenied(t, v, store)
}

func TestHeadlessGrantStoreErrorStaysDenied(t *testing.T) {
	t.Parallel()
	grants := grantedFor(gatedSpec(), obsoleteSkillArgs)
	grants.hasErr = errors.New("connection reset")
	v, store := unattended(t, headlessContext(),
		func(g *Gateway) { g.SetGrantStore(grants) }, gatedSpec(), obsoleteSkillArgs)
	assertDenied(t, v, store)
}

func TestHeadlessAskPolicyOutranksTheGrant(t *testing.T) {
	t.Parallel()
	subject := subjectFor(gatedSpec(), obsoleteSkillArgs)
	v, store := unattended(t, headlessContext(), func(g *Gateway) {
		g.SetPolicyStore(newFakePolicies(map[string]Policy{policyKey(subject.Tool, subject.Action): PolicyAsk}))
		g.SetGrantStore(grantedFor(gatedSpec(), obsoleteSkillArgs))
	}, gatedSpec(), obsoleteSkillArgs)
	assertDenied(t, v, store)
}

func TestProductionRefusesAGrant(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	g := New(config.ProfileServerProduction, store)
	g.SetGrantStore(grantedFor(gatedSpec(), obsoleteSkillArgs))
	v, err := g.Decide(headlessContext(), gatedSpec(), obsoleteSkillArgs, testKey())
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	assertDenied(t, v, store)
}

// The anti-goals of the headless "always" (FW1 peer review, M7). A grant answers only its own
// identity's gated call, and only while it exists; a person's verb and a trusted outbound send
// keep their own review whatever is granted.

func TestHeadlessGrantOfAnotherIdentityIsNotRead(t *testing.T) {
	t.Parallel()
	subject := subjectFor(gatedSpec(), obsoleteSkillArgs)
	grants := newFakeGrants()
	grants.add("00000000-0000-0000-0000-000000000002", subject.Tool, subject.Action)
	v, store := unattended(t, headlessContext(), func(g *Gateway) { g.SetGrantStore(grants) }, gatedSpec(), obsoleteSkillArgs)
	assertDenied(t, v, store)
}

func TestHeadlessRevokedGrantIsNotRead(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	g := New(config.ProfileSingleUserHardened, store)
	grants := grantedFor(gatedSpec(), obsoleteSkillArgs)
	g.SetGrantStore(grants)
	if v, err := g.Decide(headlessContext(), gatedSpec(), obsoleteSkillArgs, testKey()); err != nil || v.Decision != Allow {
		t.Fatalf("before the revoke: %+v, %v; want the grant to allow", v, err)
	}
	subject := subjectFor(gatedSpec(), obsoleteSkillArgs)
	grants.revoke(testIdentity, subject.Tool, subject.Action)
	key := testKey()
	key.ToolCallID = "call-2"
	v, err := g.Decide(headlessContext(), gatedSpec(), obsoleteSkillArgs, key)
	if err != nil || v.Decision != Deny || !v.Refusal {
		t.Fatalf("after the revoke: %+v, %v; want a refusal", v, err)
	}
	if n := len(store.reserves()); n != 1 {
		t.Fatalf("%d reservations, want only the one made before the revoke", n)
	}
	var noApprover int
	for _, fact := range store.calls() {
		if fact.Meta["reason"] == "no_approver" {
			noApprover++
		}
	}
	if noApprover != 1 {
		t.Fatalf("deny facts = %+v, want one no_approver", store.calls())
	}
}

func TestHeadlessGrantDoesNotAnswerAPersonOnlyVerb(t *testing.T) {
	t.Parallel()
	spec, args := mailWatchSpec(), json.RawMessage(teachingCalls["add_rule"])
	v, store := unattended(t, headlessContext(), func(g *Gateway) { g.SetGrantStore(grantedFor(spec, args)) }, spec, args)
	if v.Decision != Deny || !v.Refusal || len(store.reserves()) != 0 {
		t.Fatalf("verdict = %+v, reservations %d; want the needs-person refusal", v, len(store.reserves()))
	}
	assertDenyFactReason(t, store, "needs_person")
}

func TestHeadlessGrantDoesNotSendAnUnreviewedMessage(t *testing.T) {
	t.Parallel()
	spec, args := reviewedEmailSpec(), reviewedEmailArgs()
	v, store := unattended(t, headlessContext(), func(g *Gateway) { g.SetGrantStore(grantedFor(spec, args)) }, spec, args)
	if v.Decision != Deny || !v.Refusal || len(store.reserves()) != 0 {
		t.Fatalf("verdict = %+v, reservations %d; want the message-review refusal", v, len(store.reserves()))
	}
	assertDenyFactReason(t, store, "message_review")
}
