package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identityctx"
)

const testIdentity = "00000000-0000-0000-0000-000000000001"

// fakeGrants is an in-memory grantStore, keyed on the identity as the real store's RLS is.
// grantErr/hasErr force the two failure paths that must fall back rather than fail the turn.
type fakeGrants struct {
	mu       sync.Mutex
	rows     map[string]string // "identity\x00tool\x00action" -> grantedBy
	grantErr error
	hasErr   error
	granted  int
	title    string // the last grant's title
}

func newFakeGrants() *fakeGrants { return &fakeGrants{rows: map[string]string{}} }

func grantKey(identityID, tool, action string) string {
	return identityID + "\x00" + tool + "\x00" + action
}

// add records an identity's own grant, as an accept by that identity would.
func (f *fakeGrants) add(identityID, tool, action string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[grantKey(identityID, tool, action)] = identityID
}

// revoke drops a grant, as `aura gateway grants revoke` or the cockpit does.
func (f *fakeGrants) revoke(identityID, tool, action string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.rows, grantKey(identityID, tool, action))
}

func (f *fakeGrants) Grant(_ context.Context, identityID, tool, action, title, grantedBy string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.grantErr != nil {
		return f.grantErr
	}
	f.granted++
	f.title = title
	f.rows[grantKey(identityID, tool, action)] = grantedBy
	return nil
}

func (f *fakeGrants) Has(_ context.Context, identityID, tool, action string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hasErr != nil {
		return false, f.hasErr
	}
	_, ok := f.rows[grantKey(identityID, tool, action)]
	return ok, nil
}

// approvedGateway is the hardened gateway an operator has a live session with.
func approvedGateway() (*Gateway, *fakeStore, context.Context) {
	store := &fakeStore{}
	g := New(config.ProfileSingleUserHardened, store)
	return g, store, identityctx.WithIdentityID(WithResponder(context.Background()), testIdentity)
}

// answerFor is the value a button press would send for a scope, taken from the same table
// the gateway generated the options from.
func answerFor(args json.RawMessage, scope ApprovalScope) string {
	return scopeOptionValue(scope, subjectFor(gatedSpec(), args))
}

// needsCard reports whether the park round would show the operator a card for the call.
func needsCard(t *testing.T, g *Gateway, ctx context.Context, spec tools.Spec, args json.RawMessage) bool {
	t.Helper()
	r, err := g.Review(ctx, spec, args, testKey(), nil)
	if err != nil {
		t.Fatalf("Review: %v", err)
	}
	return r.Needed
}

// acceptCard is the operator's accept of the call's card, as the resolve performs it: the
// answer is read against the options the card offered, which the record stores, and the scope
// it names is recorded as a grant for the card's subject. It returns the scope that took effect.
func acceptCard(t *testing.T, g *Gateway, ctx context.Context, spec tools.Spec, args json.RawMessage, answer string) ApprovalScope {
	t.Helper()
	card, err := g.Review(ctx, spec, args, testKey(), nil)
	if err != nil || !card.Needed {
		t.Fatalf("Review = %+v, %v; want a card", card, err)
	}
	options, err := json.Marshal(card.Options)
	if err != nil {
		t.Fatal(err)
	}
	identity := identityctx.IdentityID(ctx)
	return g.RecordGrant(ctx, GrantRequest{
		ConversationID: testKey().ConversationID, IdentityID: identity, OperatorID: identity,
		Tool: card.SubjectTool, Action: card.SubjectAction, Scope: ScopeForAnswer(options, answer),
	})
}

// TestSessionScopeCoversTheRestOfTheConversation is the measured friction amendment #127
// removes: with ScopeOnce the SECOND delete needs a card again, and with ScopeSession it does
// not — including for a DIFFERENT object, which the accept of one call could never cover.
func TestSessionScopeCoversTheRestOfTheConversation(t *testing.T) {
	t.Parallel()
	first := json.RawMessage(`{"action":"delete","name":"probe-1"}`)
	second := json.RawMessage(`{"action":"delete","name":"probe-2"}`)

	t.Run("once leaves the next call parked", func(t *testing.T) {
		t.Parallel()
		g, _, ctx := approvedGateway()
		if got := acceptCard(t, g, ctx, gatedSpec(), first, answerFor(first, ScopeOnce)); got != ScopeOnce {
			t.Fatalf("scope = %q, want once", got)
		}
		if !needsCard(t, g, ctx, gatedSpec(), second) {
			t.Fatal("a one-shot accept covered another object")
		}
	})

	t.Run("session covers the next call", func(t *testing.T) {
		t.Parallel()
		g, store, ctx := approvedGateway()
		if got := acceptCard(t, g, ctx, gatedSpec(), first, answerFor(first, ScopeSession)); got != ScopeSession {
			t.Fatalf("scope = %q, want session", got)
		}
		v, err := g.Decide(ctx, gatedSpec(), second, testKey())
		if err != nil {
			t.Fatalf("Decide: %v", err)
		}
		if v.Decision != Allow {
			t.Fatalf("second delete = %q, want allow under a session grant", v.Decision)
		}
		// The audit trail must say WHY an unprompted destructive call ran.
		assertReservedScope(t, store, string(ScopeSession))
	})
}

// TestSessionScopeDiesWithItsConversation proves the session grant expires with the
// conversation — the bound that makes it safe to offer.
func TestSessionScopeDiesWithItsConversation(t *testing.T) {
	t.Parallel()
	args := json.RawMessage(`{"action":"delete","name":"probe"}`)
	g, _, ctx := approvedGateway()
	acceptCard(t, g, ctx, gatedSpec(), args, answerFor(args, ScopeSession))

	g.EvictSession(testKey().ConversationID)

	if !needsCard(t, g, ctx, gatedSpec(), args) {
		t.Fatal("a session grant outlived its conversation")
	}
}

// TestAlwaysScopePersistsAcrossARestart proves the durable grant is written and is honoured
// by a gateway with an empty memory.
func TestAlwaysScopePersistsAcrossARestart(t *testing.T) {
	t.Parallel()
	args := json.RawMessage(`{"action":"delete","name":"probe"}`)
	grants := newFakeGrants()
	g, _, ctx := approvedGateway()
	g.SetGrantStore(grants)

	if got := acceptCard(t, g, ctx, gatedSpec(), args, answerFor(args, ScopeAlways)); got != ScopeAlways {
		t.Fatalf("scope = %q, want always", got)
	}
	if grants.granted != 1 {
		t.Fatalf("durable grants written = %d, want 1", grants.granted)
	}

	// A FRESH gateway over the same durable store: nothing in memory, everything in the row.
	fresh := New(config.ProfileSingleUserHardened, &fakeStore{})
	fresh.SetGrantStore(grants)
	v, err := fresh.Decide(ctx, gatedSpec(), args, testKey())
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if v.Decision != Allow || v.Scope != ScopeAlways {
		t.Fatalf("verdict = %+v, want allow/always across a restart", v)
	}
}

// An always grant keeps the title of the card that created it; a session grant writes nothing.
func TestAlwaysGrantKeepsTheCardsTitle(t *testing.T) {
	t.Parallel()
	grants := newFakeGrants()
	g, _, ctx := approvedGateway()
	g.SetGrantStore(grants)
	identity := identityctx.IdentityID(ctx)
	request := GrantRequest{
		ConversationID: testKey().ConversationID, IdentityID: identity, OperatorID: identity,
		Tool: "skill_manage", Action: "delete", Title: "Delete a skill", Scope: ScopeSession,
	}
	g.RecordGrant(ctx, request)
	if grants.granted != 0 {
		t.Fatalf("a session grant wrote %d durable rows", grants.granted)
	}
	request.Scope = ScopeAlways
	if got := g.RecordGrant(ctx, request); got != ScopeAlways || grants.title != "Delete a skill" {
		t.Fatalf("scope = %q, stored title = %q; want always and the card's title", got, grants.title)
	}
}

// TestGrantOnSendEmailDoesNotCoverDeleteEmail is the amendment's own example, run on the
// PIM's own tools: send_email and delete_email are both destructive. A grant on one must
// leave the other parked, or "always approve" on mail quietly authorizes deletions.
func TestGrantOnSendEmailDoesNotCoverDeleteEmail(t *testing.T) {
	t.Parallel()
	mail := json.RawMessage(`{"to":"a@b.c"}`)
	grants := newFakeGrants()
	g, _, ctx := approvedGateway()
	g.SetGrantStore(grants)
	send := destructiveMCPSpec("calendar__send_email")

	if scope := acceptCard(t, g, ctx, send, mail, scopeOptionValue(ScopeAlways, subjectFor(send, mail))); scope != ScopeAlways {
		t.Fatalf("scope = %q, want always", scope)
	}

	granted, err := g.Decide(ctx, send, json.RawMessage(`{"to":"d@e.f"}`), testKey())
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if granted.Decision != Allow {
		t.Fatalf("a second send_email = %q, want allow under the grant", granted.Decision)
	}
	if !needsCard(t, g, ctx, destructiveMCPSpec("calendar__delete_email"), json.RawMessage(`{"emailId":"m-1"}`)) {
		t.Fatal("a mail grant authorized deletions")
	}
}

// TestAlwaysDegradesRatherThanLying is the honesty property: when the widest scope cannot be
// persisted, the operator gets the next-widest one they CAN be given — never "always"
// reported over a failed INSERT, and never a silent nothing.
func TestAlwaysDegradesRatherThanLying(t *testing.T) {
	t.Parallel()
	args := json.RawMessage(`{"action":"delete","name":"probe"}`)
	always := answerFor(args, ScopeAlways)

	cases := []struct {
		name    string
		store   *fakeGrants
		unnamed bool // drop the authenticated identity
	}{
		{name: "no durable store"},
		{name: "write fails", store: &fakeGrants{rows: map[string]string{}, grantErr: errors.New("boom")}},
		{name: "no authenticated identity", store: newFakeGrants(), unnamed: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g, _, ctx := approvedGateway()
			if tc.store != nil {
				g.SetGrantStore(tc.store)
			}
			if tc.unnamed {
				ctx = WithResponder(context.Background())
			}
			if scope := acceptCard(t, g, ctx, gatedSpec(), args, always); scope != ScopeSession {
				t.Fatalf("scope = %q, want session — an unpersistable always must degrade, not lie", scope)
			}
			// And the degraded grant must actually WORK for this conversation, or the
			// operator paid for a widening they did not get.
			next, err := g.Decide(ctx, gatedSpec(), json.RawMessage(`{"action":"delete","name":"other"}`), testKey())
			if err != nil {
				t.Fatalf("Decide: %v", err)
			}
			if next.Decision != Allow {
				t.Fatalf("degraded grant did not cover the conversation: %q", next.Decision)
			}
		})
	}
}

// TestGrantLookupErrorFallsThroughToTheCard proves a policy READ failing fails to the
// operator's card, never to an allow and never to a broken turn.
func TestGrantLookupErrorFallsThroughToTheCard(t *testing.T) {
	t.Parallel()
	grants := newFakeGrants()
	grants.hasErr = errors.New("postgres is down")
	g, _, ctx := approvedGateway()
	g.SetGrantStore(grants)

	if !needsCard(t, g, ctx, gatedSpec(), json.RawMessage(`{"action":"delete","name":"x"}`)) {
		t.Fatal("a failed grant read did not fall through to the card")
	}
}

// TestCardCarriesTheScopeOptions proves the card offers the three server-generated scopes:
// the operator can only choose from what the host wrote.
func TestCardCarriesTheScopeOptions(t *testing.T) {
	t.Parallel()
	args := json.RawMessage(`{"action":"delete","name":"x"}`)
	g, _, ctx := approvedGateway()

	r, err := g.Review(ctx, gatedSpec(), args, testKey(), nil)
	if err != nil || !r.Needed {
		t.Fatalf("Review = %+v, %v", r, err)
	}
	want := scopeOptions(subjectFor(gatedSpec(), args), "")
	if len(r.Options) != len(want) {
		t.Fatalf("options = %v, want %v", r.Options, want)
	}
	for i, w := range want {
		if r.Options[i] != w {
			t.Fatalf("option[%d] = %+v, want %+v", i, r.Options[i], w)
		}
	}
}

// TestProductionRefusesEveryScope is WR-01 defense-in-depth carried onto the new surface: a
// production run shows no card and records no grant by any path.
func TestProductionRefusesEveryScope(t *testing.T) {
	t.Parallel()
	args := json.RawMessage(`{"action":"delete","name":"x"}`)
	grants := newFakeGrants()
	g := New(config.ProfileServerProduction, &fakeStore{})
	g.SetGrantStore(grants)
	ctx := identityctx.WithIdentityID(WithResponder(context.Background()), testIdentity)

	if needsCard(t, g, ctx, gatedSpec(), args) {
		t.Fatal("production showed a card")
	}
	for _, s := range []ApprovalScope{ScopeSession, ScopeAlways} {
		got := g.RecordGrant(context.Background(), GrantRequest{
			ConversationID: testKey().ConversationID, IdentityID: testIdentity, OperatorID: testIdentity,
			Tool: "skill_manage", Action: "delete", Scope: s,
		})
		if got != ScopeOnce {
			t.Fatalf("RecordGrant(%s) under production = %q, want once", s, got)
		}
	}
	if _, ok := g.approvals.SessionGrant(testKey().ConversationID, grantSubject{Tool: "skill_manage", Action: "delete"}); ok || grants.granted != 0 {
		t.Fatal("RecordGrant under production recorded a grant")
	}
}

// assertReservedScope checks the reservation start recorded which standing grant let the
// call through.
func assertReservedScope(t *testing.T, store *fakeStore, want string) {
	t.Helper()
	store.mu.Lock()
	defer store.mu.Unlock()
	for _, e := range store.reserved {
		if e.Meta["approval_scope"] == want {
			return
		}
	}
	t.Fatalf("no reservation carries approval_scope=%q: %+v", want, store.reserved)
}

// GrantsApply is the one rule the cockpit's standing-approvals notice reads (FW1b G-M9).
func TestGrantsApplyOnlyUnderSingleUserHardened(t *testing.T) {
	t.Parallel()
	for profile, want := range map[config.RuntimeProfile]bool{
		config.ProfileDev: false, config.ProfileLocalTrusted: false,
		config.ProfileSingleUserHardened: true, config.ProfileServerProduction: false,
	} {
		if got := GrantsApply(profile); got != want {
			t.Fatalf("GrantsApply(%s) = %v, want %v", profile, got, want)
		}
	}
}

// RecordGrant records only where gateway approvals exist: single_user_hardened. Under dev and
// local_trusted nothing is gated, and under server_production nothing is approved (WR-01).
func TestRecordGrantOnlyUnderSingleUserHardened(t *testing.T) {
	t.Parallel()
	for _, profile := range []config.RuntimeProfile{config.ProfileDev, config.ProfileLocalTrusted, config.ProfileServerProduction} {
		grants := newFakeGrants()
		g := New(profile, &fakeStore{})
		g.SetGrantStore(grants)
		for _, s := range []ApprovalScope{ScopeSession, ScopeAlways} {
			got := g.RecordGrant(context.Background(), GrantRequest{
				ConversationID: testKey().ConversationID, IdentityID: testIdentity, OperatorID: testIdentity,
				Tool: "skill_manage", Action: "delete", Scope: s,
			})
			if got != ScopeOnce {
				t.Fatalf("RecordGrant(%s) under %s = %q, want once", s, profile, got)
			}
		}
		if _, ok := g.approvals.SessionGrant(testKey().ConversationID, grantSubject{Tool: "skill_manage", Action: "delete"}); ok || grants.granted != 0 {
			t.Fatalf("RecordGrant under %s recorded a grant", profile)
		}
	}
}

// A grant is keyed on its conversation and its subject: without either, RecordGrant records
// nothing and so reports no scope it did not record.
func TestRecordGrantNeedsAConversationAndATool(t *testing.T) {
	t.Parallel()
	for name, r := range map[string]GrantRequest{
		"no conversation": {IdentityID: testIdentity, OperatorID: testIdentity, Tool: "skill_manage", Action: "delete"},
		"no tool":         {ConversationID: testKey().ConversationID, IdentityID: testIdentity, OperatorID: testIdentity, Action: "delete"},
	} {
		for _, s := range []ApprovalScope{ScopeSession, ScopeAlways} {
			grants := newFakeGrants()
			g := New(config.ProfileSingleUserHardened, &fakeStore{})
			g.SetGrantStore(grants)
			r.Scope = s
			if got := g.RecordGrant(context.Background(), r); got != ScopeOnce {
				t.Fatalf("%s: RecordGrant(%s) = %q, want once", name, s, got)
			}
			if _, ok := g.approvals.SessionGrant(r.ConversationID, grantSubject{Tool: r.Tool, Action: r.Action}); ok || grants.granted != 0 {
				t.Fatalf("%s: RecordGrant(%s) recorded a grant", name, s)
			}
		}
	}
}

// A scope read back from a record that is no scope this package knows grants nothing.
func TestRecordGrantOfAnUnknownScopeIsOnce(t *testing.T) {
	t.Parallel()
	grants := newFakeGrants()
	g := New(config.ProfileSingleUserHardened, &fakeStore{})
	g.SetGrantStore(grants)
	got := g.RecordGrant(context.Background(), GrantRequest{
		ConversationID: testKey().ConversationID, IdentityID: testIdentity, OperatorID: testIdentity,
		Tool: "skill_manage", Action: "delete", Scope: ApprovalScope("forever"),
	})
	if got != ScopeOnce || grants.granted != 0 {
		t.Fatalf("RecordGrant(forever) = %q with %d durable grant(s), want once and none", got, grants.granted)
	}
	if _, ok := g.approvals.SessionGrant(testKey().ConversationID, grantSubject{Tool: "skill_manage", Action: "delete"}); ok {
		t.Fatal("RecordGrant(forever) recorded a session grant")
	}
}
