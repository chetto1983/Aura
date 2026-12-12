package gateway

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/idempotency"
	"github.com/chetto1983/aura/internal/scoring"
)

func acquiringOperations() *fakeOperationRegistry {
	return &fakeOperationRegistry{decision: idempotency.BeginDecision{Decision: idempotency.DecisionAcquired, ClaimToken: 1}}
}

// A scheduled run erases memory without a responder and without a consent naming it
// (operator, 2026-12-12; prd.md §5). It is still reserved, so the ledger says what was erased.
func TestAHeadlessRunErasesMemoryAndTheLedgerKeepsIt(t *testing.T) {
	t.Parallel()
	spec := ordinaryMCPSpec("memory__memory_forget")
	args := json.RawMessage(`{"entity":"throwaway"}`)
	store := &fakeStore{}
	g := New(config.ProfileSingleUserHardened, store)
	g.SetOperationRegistry(acquiringOperations())

	v, err := g.Decide(injectionOperationContext(t, spec, args, "erase"), spec, args, testKey())
	if err != nil {
		t.Fatalf("Decide: %v", err)
	}
	if v.Decision != Allow || v.Tier != scoring.Normal {
		t.Fatalf("verdict = %+v, want allow/normal", v)
	}
	if len(store.reserves()) != 1 {
		t.Fatalf("%d reservations, want the erasure on the ledger once", len(store.reserves()))
	}
}

func TestAnInteractiveErasureDoesNotAskTheOperator(t *testing.T) {
	t.Parallel()
	g := New(config.ProfileSingleUserHardened, &fakeStore{})
	r, err := g.Review(WithResponder(context.Background()), ordinaryMCPSpec("memory__memory_forget"),
		json.RawMessage(`{"entity":"throwaway"}`), testKey(), nil)
	if err != nil || r.Needed {
		t.Fatalf("Review = %+v, %v; want no card", r, err)
	}
}
