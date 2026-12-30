package gateway

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
)

// scopesOf are the scopes a card offers, in its order.
func scopesOf(t *testing.T, options []ScopeOption) []ApprovalScope {
	t.Helper()
	scopes := make([]ApprovalScope, len(options))
	for i, o := range options {
		scopes[i] = scopeFromOptions(options, o.Value)
	}
	return scopes
}

// A chat that never ends offers no "for this conversation": it would last for good there.
func TestTheCardOfAnEndlessChatOffersNoSession(t *testing.T) {
	t.Parallel()
	args := json.RawMessage(`{"action":"delete","name":"probe"}`)
	for name, tc := range map[string]struct {
		policy        Policy
		here, endless []ApprovalScope
	}{
		"by its tier":      {"", []ApprovalScope{ScopeOnce, ScopeSession, ScopeAlways}, []ApprovalScope{ScopeOnce, ScopeAlways}},
		"by an ask policy": {PolicyAsk, []ApprovalScope{ScopeOnce, ScopeSession}, []ApprovalScope{ScopeOnce}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g, _, ctx := policyGateway(map[string]Policy{policyKey("skill_manage", "delete"): tc.policy})
			here, err := g.Review(ctx, gatedSpec(), args, testKey(), nil)
			if err != nil {
				t.Fatal(err)
			}
			endless, err := g.Review(WithoutSessionScope(ctx), gatedSpec(), args, testKey(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := scopesOf(t, here.Options); !slices.Equal(got, tc.here) {
				t.Errorf("a chat that ends offers %v, want %v", got, tc.here)
			}
			if got := scopesOf(t, endless.Options); !slices.Equal(got, tc.endless) {
				t.Errorf("an endless chat offers %v, want %v", got, tc.endless)
			}
		})
	}
}

// A session answer that comes for a card of an endless chat, and an "always" that cannot be
// written, authorize the one call. An "always" that is written stands there as anywhere.
func TestAnEndlessChatKeepsNoSessionGrant(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		asked, want ApprovalScope
		store       *fakeGrants
	}{
		"session":               {ScopeSession, ScopeOnce, newFakeGrants()},
		"always with no store":  {ScopeAlways, ScopeOnce, nil},
		"always with its store": {ScopeAlways, ScopeAlways, newFakeGrants()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g, _, ctx := approvedGateway()
			if tc.store != nil {
				g.SetGrantStore(tc.store)
			}
			ctx = WithoutSessionScope(ctx)
			identity := identityctx.IdentityID(ctx)
			got := g.RecordGrant(ctx, GrantRequest{
				ConversationID: testKey().ConversationID, IdentityID: identity, OperatorID: identity,
				Tool: "skill_manage", Action: "delete", Scope: tc.asked,
			})
			if got != tc.want {
				t.Errorf("scope = %q, want %q", got, tc.want)
			}
			if _, ok := g.approvals.SessionGrant(testKey().ConversationID, grantSubject{Tool: "skill_manage", Action: "delete"}); ok {
				t.Error("a session grant is kept")
			}
			if needs := needsCard(t, g, ctx, gatedSpec(), json.RawMessage(`{"action":"delete","name":"other"}`)); needs != (tc.want == ScopeOnce) {
				t.Errorf("the next call needs a card: %v", needs)
			}
		})
	}
}

// Clearing a chat ends its session grants, not another chat's, and an unconfirmed send still
// stops the message from going twice.
func TestForgettingTheSessionGrantsKeepsTheUnconfirmedSends(t *testing.T) {
	t.Parallel()
	g, _, ctx := approvedGateway()
	conv, subject := testKey().ConversationID, grantSubject{Tool: "skill_manage", Action: "delete"}
	for _, id := range []string{conv, "another"} {
		g.approvals.GrantSession(id, subject, ResolvedApproval{Approved: true})
	}
	g.SendUnconfirmed(ctx, conv, whatsAppSendSpec(), json.RawMessage(hers))

	g.ForgetSessionGrants(conv)

	if _, ok := g.approvals.SessionGrant(conv, subject); ok {
		t.Error("the chat keeps its session grant")
	}
	if _, ok := g.approvals.SessionGrant("another", subject); !ok {
		t.Error("another chat lost its session grant")
	}
	if !g.repeatsUnconfirmed(ctx, conv, whatsAppSendSpec(), json.RawMessage(hers)) {
		t.Error("the unconfirmed send is forgotten: the message could go twice")
	}
	(*Gateway)(nil).ForgetSessionGrants(conv)
}
