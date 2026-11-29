package gateway

import (
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
)

// A session grant is on the verb: it outlives the call that granted it, reading it does not
// spend it, and it covers neither another action of the same tool nor another conversation.
func TestSessionGrantIsKeyedOnTheConversationAndTheSubject(t *testing.T) {
	t.Parallel()
	led := NewGatewayApprovals()
	subject := grantSubject{Tool: "board", Action: "delete"}
	led.GrantSession("conv-1", subject, ResolvedApproval{Approved: true, OperatorID: "op-7"})

	for range 2 {
		if r, ok := led.SessionGrant("conv-1", subject); !ok || !r.Approved || r.OperatorID != "op-7" {
			t.Fatalf("SessionGrant = %+v, %v; want the grant, read twice", r, ok)
		}
	}
	if _, ok := led.SessionGrant("conv-1", grantSubject{Tool: "board", Action: "purge"}); ok {
		t.Fatal("a grant on board delete covered board purge")
	}
	if _, ok := led.SessionGrant("conv-2", subject); ok {
		t.Fatal("a grant crossed into another conversation")
	}
}

// Evict is a session grant's expiry: it drops the conversation's grants and no other's.
func TestEvictDropsOnlyTheConversationsGrants(t *testing.T) {
	t.Parallel()
	led := NewGatewayApprovals()
	subject := grantSubject{Tool: "skill_manage", Action: "delete"}
	led.GrantSession("conv-A", subject, ResolvedApproval{Approved: true})
	led.GrantSession("conv-AB", subject, ResolvedApproval{Approved: true})

	led.Evict("conv-A")
	if _, ok := led.SessionGrant("conv-A", subject); ok {
		t.Fatal("Evict left the conversation's grant")
	}
	if _, ok := led.SessionGrant("conv-AB", subject); !ok {
		t.Fatal("Evict dropped a grant of a conversation whose id it prefixes")
	}
	led.Evict("conv-unknown")
}

// A nil ledger is an inert no-op, and an empty coordinate records nothing: no key collides on
// the empty string.
func TestGatewayApprovalsNilSafeAndGuarded(t *testing.T) {
	t.Parallel()
	var none *GatewayApprovals
	none.GrantSession("c", grantSubject{Tool: "t"}, ResolvedApproval{Approved: true})
	if _, ok := none.SessionGrant("c", grantSubject{Tool: "t"}); ok {
		t.Fatal("a nil ledger reported a grant")
	}
	none.Evict("c")

	led := NewGatewayApprovals()
	led.GrantSession("", grantSubject{Tool: "t"}, ResolvedApproval{Approved: true})
	led.GrantSession("c", grantSubject{Action: "a"}, ResolvedApproval{Approved: true})
	if _, ok := led.SessionGrant("", grantSubject{Tool: "t"}); ok {
		t.Fatal("an empty conversation recorded a grant")
	}
	if _, ok := led.SessionGrant("c", grantSubject{Action: "a"}); ok {
		t.Fatal("an empty tool recorded a grant")
	}
}

// The fingerprint an accept is pinned to absorbs cosmetic JSON differences (key order,
// whitespace), while a semantic difference yields a distinct fingerprint (T-35-06-02).
func TestGatewayArgsFingerprintCanonicalEquality(t *testing.T) {
	t.Parallel()
	a := json.RawMessage(`{"goals":["build x","test y"],"depth":2}`)
	b := json.RawMessage(`{ "depth": 2, "goals": ["build x", "test y"] }`)
	if tools.CallFingerprint(a) != tools.CallFingerprint(b) {
		t.Fatal("cosmetically-different but canonical-equal args must share a fingerprint")
	}
	c := json.RawMessage(`{"goals":["build x","DROP TABLE"],"depth":2}`)
	if tools.CallFingerprint(a) == tools.CallFingerprint(c) {
		t.Fatal("semantically-different args must yield a different fingerprint")
	}
	e := json.RawMessage(`{"goals":["build x","test y"],"depth":3}`)
	if tools.CallFingerprint(a) == tools.CallFingerprint(e) {
		t.Fatal("a changed scalar value must yield a different fingerprint")
	}
}
