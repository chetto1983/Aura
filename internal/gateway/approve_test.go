package gateway

import (
	"context"
	"testing"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// TestApproveProductionDenies proves D-03b: server_production refuses a gated call EVEN WITH a
// responder present (identity is unverified pre-Phase-36), and durably records the
// degraded_deny terminal fact (D-03 point 1).
func TestApproveProductionDenies(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	g := New(config.ProfileServerProduction, store)

	v, err := g.Decide(WithResponder(context.Background()), gatedSpec(), gatedArgs(), testKey())
	if err != nil || v.Decision != Deny {
		t.Fatalf("Decide = %+v, %v; want deny", v, err)
	}
	assertDegradedDenyFact(t, store)
}

// TestApproveHeadlessDenies proves D-03a: a hardened profile with NO positively-known
// responder (a headless swarm/cron run) refuses and records the fact.
func TestApproveHeadlessDenies(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	g := New(config.ProfileSingleUserHardened, store)

	v, err := g.Decide(context.Background(), gatedSpec(), gatedArgs(), testKey())
	if err != nil || v.Decision != Deny {
		t.Fatalf("Decide = %+v, %v; want deny (no responder → default DENY)", v, err)
	}
	assertDegradedDenyFact(t, store)
}

// TestApproveIsHostSideOnly proves D-03c: model-supplied arguments can never obtain an Allow
// for a gated mutating call — the responder signal is host-side (WithResponder), and an
// operator's accept is the host's tools.ApprovedCall, neither derivable from the arguments.
func TestApproveIsHostSideOnly(t *testing.T) {
	t.Parallel()
	modelArgs := mustDecideArgs(t, map[string]any{
		"action": "delete", "name": "x", "decision": "approve", "approved": true})
	for name, ctx := range map[string]context.Context{
		"no responder": context.Background(),
		"responder":    WithResponder(context.Background()),
	} {
		g := New(config.ProfileSingleUserHardened, &fakeStore{})
		if v, _ := g.Decide(ctx, gatedSpec(), modelArgs, testKey()); v.Decision == Allow {
			t.Fatalf("%s: model self-approval leaked: %+v", name, v)
		}
	}
}

// assertDegradedDenyFact asserts the fake store captured exactly one degraded_deny
// terminal decision-fact: an END row (event_kind='end', status='error'), reason=no_approver
// in Meta, keyed on the ORIGINATING conversation UUID (D-03 point 1 / GATE-01).
func assertDegradedDenyFact(t *testing.T, store *fakeStore) {
	t.Helper()
	rows := store.calls()
	if len(rows) != 1 {
		t.Fatalf("degraded_deny wrote %d rows, want 1 terminal fact", len(rows))
	}
	f := rows[0]
	if f.Event != toolinvocations.EventEnd {
		t.Fatalf("degraded_deny event = %q, want end (the only legal terminal shape)", f.Event)
	}
	if f.Status != "error" {
		t.Fatalf("degraded_deny status = %q, want error", f.Status)
	}
	if f.ConversationID != testKey().ConversationID {
		t.Fatalf("degraded_deny conv = %q, want originating UUID", f.ConversationID)
	}
	if f.Meta["degraded_deny"] != true || f.Meta["reason"] != "no_approver" {
		t.Fatalf("degraded_deny meta = %v, want degraded_deny/no_approver", f.Meta)
	}
}
