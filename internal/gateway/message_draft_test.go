package gateway

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/messagedrafts"
)

func TestMessageDraftGatewayChecksExactClaimBeforeReserving(t *testing.T) {
	spec := reviewedSendSpec()
	args := reviewedSendArgs()
	key := testKey()
	claim := reviewedSendClaim(t, key, args)
	store := &fakeStore{}
	gateway := New(config.ProfileSingleUserHardened, store)
	ownerCtx := identityctx.WithIdentityID(t.Context(), claim.IdentityID)

	bad := []struct {
		name  string
		ctx   context.Context
		spec  tools.Spec
		args  json.RawMessage
		key   ReservationKey
		claim messagedrafts.Draft
	}{
		{name: "other owner", ctx: identityctx.WithIdentityID(t.Context(), "other"), spec: spec, args: args, key: key, claim: claim},
		{name: "other registered name", ctx: ownerCtx, spec: tools.Spec{Name: "other__send_message", TrustedRecipeSource: spec.TrustedRecipeSource, TrustedRecipeTool: spec.TrustedRecipeTool}, args: args, key: key, claim: claim},
		{name: "edited destination", ctx: ownerCtx, spec: spec, args: json.RawMessage(`{"recipient":"67890","message":"Reviewed"}`), key: key, claim: claim},
		{name: "other request", ctx: ownerCtx, spec: spec, args: args, key: ReservationKey{ConversationID: key.ConversationID, ToolCallID: key.ToolCallID, RequestID: "other"}, claim: claim},
		{name: "other call", ctx: ownerCtx, spec: spec, args: args, key: ReservationKey{ConversationID: key.ConversationID, ToolCallID: "other", RequestID: key.RequestID}, claim: claim},
		{name: "other conversation", ctx: ownerCtx, spec: spec, args: args, key: ReservationKey{ConversationID: "33333333-3333-3333-3333-333333333333", ToolCallID: key.ToolCallID, RequestID: key.RequestID}, claim: claim},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			verdict, err := gateway.Decide(WithReviewedMessageDraft(tc.ctx, tc.claim), tc.spec, tc.args, tc.key)
			if err != nil || verdict.Decision != Deny || len(store.reserves()) != 0 {
				t.Fatalf("mismatched review = (%+v, %v), reserves=%d", verdict, err, len(store.reserves()))
			}
		})
	}
	verdict, err := gateway.Decide(WithReviewedMessageDraft(ownerCtx, claim), spec, args, key)
	if err != nil || verdict.Decision != Allow || len(store.reserves()) != 1 {
		t.Fatalf("exact reviewed send = (%+v, %v), reserves=%d", verdict, err, len(store.reserves()))
	}
}

// A review covers one outbound send. A claim riding a call that sends nothing must not
// carry it past the gate either.
func TestAReviewClaimOnACallThatSendsNothingIsRefused(t *testing.T) {
	t.Parallel()
	key := testKey()
	claim := reviewedSendClaim(t, key, reviewedSendArgs())
	ctx := WithReviewedMessageDraft(identityctx.WithIdentityID(t.Context(), claim.IdentityID), claim)
	store := &fakeStore{}
	verdict, err := New(config.ProfileSingleUserHardened, store).Decide(ctx, tools.Spec{Name: "board", Mutating: true}, json.RawMessage(`{"action":"list"}`), key)
	if err != nil || verdict.Decision != Deny || !verdict.Refusal || len(store.reserves()) != 0 {
		t.Fatalf("claim on a board call = (%+v, %v), reserves=%d; want a refusal", verdict, err, len(store.reserves()))
	}
}

// The exact reviewed send goes out in every profile; only a strict one reserves it, at the
// Destructive tier whatever the spec said.
func TestAnExactReviewedSendIsAllowedInEveryProfile(t *testing.T) {
	t.Parallel()
	key := testKey()
	args := reviewedSendArgs()
	claim := reviewedSendClaim(t, key, args)
	ctx := WithReviewedMessageDraft(identityctx.WithIdentityID(t.Context(), claim.IdentityID), claim)

	var absent *Gateway
	if verdict, err := absent.Decide(ctx, reviewedSendSpec(), args, key); err != nil || verdict.Decision != Allow {
		t.Errorf("nil gateway: reviewed send = (%+v, %v), want allow", verdict, err)
	}
	for _, profile := range []config.RuntimeProfile{config.ProfileDev, config.ProfileLocalTrusted} {
		store := &fakeStore{}
		verdict, err := New(profile, store).Decide(ctx, reviewedSendSpec(), args, key)
		if err != nil || verdict.Decision != Allow || len(store.reserves()) != 0 || len(store.calls()) != 0 {
			t.Errorf("%s: reviewed send = (%+v, %v), reserves=%d facts=%d; want allow and no row", profile, verdict, err, len(store.reserves()), len(store.calls()))
		}
	}
	store := &fakeStore{}
	verdict, err := New(config.ProfileSingleUserHardened, store).Decide(ctx, reviewedSendSpec(), args, key)
	if err != nil || verdict.Decision != Allow || len(store.reserves()) != 1 {
		t.Fatalf("strict: reviewed send = (%+v, %v), reserves=%d; want allow and one reservation", verdict, err, len(store.reserves()))
	}
	if tier := store.reserves()[0].Meta["gateway_tier"]; tier != "destructive" {
		t.Errorf("reserved at tier %v, want destructive", tier)
	}
}

// Under a strict profile a reviewed send still enters the operation registry: a refusal there
// stops it before the reservation, and an acquired claim travels with the verdict.
func TestAReviewedSendGoesThroughTheOperationRegistry(t *testing.T) {
	t.Parallel()
	key := testKey()
	spec := reviewedSendSpec()
	spec.OperationScope = tools.OperationScopeAgent
	spec.OperationNormalizer = tools.OperationNormalizerCanonical
	spec.ReplayPolicy = tools.ReplayToolResult
	args := reviewedSendArgs()
	claim := reviewedSendClaim(t, key, args)
	owner := identityctx.WithIdentityID(t.Context(), claim.IdentityID)

	store := &fakeStore{}
	g := New(config.ProfileSingleUserHardened, store)
	g.SetOperationRegistry(&fakeOperationRegistry{})
	verdict, err := g.Decide(WithReviewedMessageDraft(owner, claim), spec, args, key)
	if err != nil || verdict.Decision != Deny || verdict.Reason != "operation context missing" || len(store.reserves()) != 0 {
		t.Fatalf("no operation context = (%+v, %v), reserves=%d; want the registry's deny", verdict, err, len(store.reserves()))
	}

	// The bridge may hand over the send as a plain call; the reviewed path makes it a
	// mutation itself, and the operation's fingerprint is taken over that.
	mutating := spec
	spec.Mutating = false
	fingerprint, err := tools.OperationFingerprint(mutating, args)
	if err != nil {
		t.Fatal(err)
	}
	opCtx, err := idempotency.WithOperation(owner, idempotency.Operation{
		Key:         idempotency.OperationKey{IdentityID: claim.IdentityID, Scope: idempotency.ScopeAgentTool, Key: "send-1"},
		Fingerprint: fingerprint,
	})
	if err != nil {
		t.Fatal(err)
	}
	g.SetOperationRegistry(&fakeOperationRegistry{decision: idempotency.BeginDecision{Decision: idempotency.DecisionAcquired, ClaimToken: 7}})
	verdict, err = g.Decide(WithReviewedMessageDraft(opCtx, claim), spec, args, key)
	if err != nil || verdict.Decision != Allow || verdict.OperationDecision != idempotency.DecisionAcquired || verdict.OperationClaimToken != 7 {
		t.Fatalf("acquired operation = (%+v, %v), want allow carrying the claim", verdict, err)
	}
}

func reviewedSendSpec() tools.Spec {
	spec := whatsAppSendSpec()
	spec.Name = "namespace_that_is_very_long_and_needs_truncate__c_0123456789ab"
	return spec
}

func reviewedSendArgs() json.RawMessage {
	return json.RawMessage(`{"recipient":"12345","message":"Reviewed"}`)
}

func reviewedSendClaim(t *testing.T, key ReservationKey, args json.RawMessage) messagedrafts.Draft {
	t.Helper()
	target := messagedrafts.Target{Recipe: "recipe:whatsapp", Tool: "send_message"}
	canonical, err := messagedrafts.MergeApprovedArgs(target, args, nil)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint, err := messagedrafts.Fingerprint(target, canonical)
	if err != nil {
		t.Fatal(err)
	}
	return messagedrafts.Draft{
		ID: key.RequestID, IdentityID: "11111111-1111-4111-8111-111111111111", ConversationID: key.ConversationID,
		ToolCallID: key.ToolCallID, RegisteredToolName: reviewedSendSpec().Name, Target: target,
		Status: messagedrafts.StatusDispatching, EffectiveArgs: canonical, EffectiveFingerprint: fingerprint,
	}
}
