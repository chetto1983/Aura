package arcadedb

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestMemoryBatch_SupersedeExactTarget(t *testing.T) {
	const identity = "identity-a"
	oldFact := memoryBatchTestStoredFact("Davide", "lives_in", "Torino", "run-old")
	backend := newMemoryBatchFakeBackend(identity, memoryBatchTestState(oldFact))
	replacement := memoryBatchTestUpsert("Davide", "lives_in", "Caraglio", "run-new")
	replacement.Type = MemoryBatchSupersedeFact
	replacement.Fact.TargetFactKey = oldFact.FactKey
	replacement.Fact.ValidFrom = oldFact.ValidFrom.Add(time.Hour)

	result, err := applyMemoryBatch(
		context.Background(), memoryBatchTestActor(identity),
		MemoryBatchRequest{IdempotencyKey: "supersede-1", Operations: []MemoryBatchOperation{replacement}},
		now, defaultMemoryLimits, backend,
	)
	if err != nil {
		t.Fatalf("supersede: %v", err)
	}
	if len(result.Operations) != 1 || result.Operations[0].Superseded != 1 {
		t.Fatalf("result = %+v", result)
	}
	active := 0
	historical := 0
	for _, fact := range backend.snapshot(identity).Facts {
		if memoryBatchFactActive(fact, now) {
			active++
			if fact.Fact.Object != "Caraglio" {
				t.Fatalf("active replacement = %+v", fact)
			}
		} else {
			historical++
		}
	}
	if active != 1 || historical != 1 {
		t.Fatalf("active=%d historical=%d", active, historical)
	}
}

func TestMemoryBatch_AmbiguousSupersedeRollsBack(t *testing.T) {
	const identity = "identity-a"
	initial := memoryBatchTestState(
		memoryBatchTestStoredFact("Davide", "likes", "Coffee", "run-coffee"),
		memoryBatchTestStoredFact("Davide", "likes", "Tea", "run-tea"),
	)
	backend := newMemoryBatchFakeBackend(identity, initial)
	replacement := memoryBatchTestUpsert("Davide", "likes", "Water", "run-water")
	replacement.Type = MemoryBatchSupersedeFact

	_, err := applyMemoryBatch(
		context.Background(), memoryBatchTestActor(identity),
		MemoryBatchRequest{IdempotencyKey: "supersede-ambiguous", Operations: []MemoryBatchOperation{replacement}},
		now, defaultMemoryLimits, backend,
	)
	var batchErr *MemoryBatchError
	if !errors.As(err, &batchErr) || batchErr.Index != 0 || batchErr.Code != "target_ambiguous" {
		t.Fatalf("error = %v", err)
	}
	if got := backend.snapshot(identity); !reflect.DeepEqual(got, initial) {
		t.Fatalf("ambiguous supersede changed state: got=%+v want=%+v", got, initial)
	}
}

func TestMemoryBatch_MergeFoldsCollisionAndProvenance(t *testing.T) {
	const identity = "identity-a"
	alias := memoryBatchTestStoredFact("D. Marchetto", "likes", "Coffee", "run-alias")
	canonical := memoryBatchTestStoredFact("Davide", "likes", "Coffee", "run-canonical")
	backend := newMemoryBatchFakeBackend(identity, memoryBatchTestState(alias, canonical))

	result, err := applyMemoryBatch(
		context.Background(), memoryBatchTestActor(identity),
		MemoryBatchRequest{IdempotencyKey: "merge-1", Operations: []MemoryBatchOperation{{
			Type:  MemoryBatchMergeEntities,
			Merge: &MemoryBatchMerge{Source: "D. Marchetto", Target: "Davide"},
		}}}, now, defaultMemoryLimits, backend,
	)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if result.Operations[0].Moved != 1 || result.Operations[0].Dropped != 1 {
		t.Fatalf("merge result = %+v", result.Operations[0])
	}
	final := backend.snapshot(identity)
	if _, exists := final.Entities["D. Marchetto"]; exists || len(final.Facts) != 1 {
		t.Fatalf("merge final state = %+v", final)
	}
	for _, fact := range final.Facts {
		if fact.Fact.Subject != "Davide" || len(fact.Sources) != 2 {
			t.Fatalf("merged fact = %+v", fact)
		}
	}
}

func TestMemoryBatch_CompileRejectsMalformedUnion(t *testing.T) {
	operation := memoryBatchTestUpsert("Davide", "likes", "Coffee", "run-1")
	operation.Forget = &ForgetFilter{Subject: "Davide"}
	_, err := CompileMemoryBatch(MemoryBatchRequest{
		IdempotencyKey: "malformed-1", Operations: []MemoryBatchOperation{operation},
	}, defaultMemoryLimits)
	var batchErr *MemoryBatchError
	if !errors.As(err, &batchErr) || batchErr.Index != 0 || batchErr.Code != "malformed_operation" {
		t.Fatalf("error = %v", err)
	}
}

// A supersede whose new fact already exists still closes the fact it names: a duplicate
// written under a second predicate folds onto the one already held, which was a silent
// no-op until 2026-12-11 (verification/2026-12-11-memory-tidy-model-in-the-loop.md).
func TestMemoryBatch_SupersedeOntoExistingFactClosesTheTarget(t *testing.T) {
	const identity = "identity-a"
	held := memoryBatchTestStoredFact("Marco Rossi", "works_at", "ACME SpA", "run-old")
	duplicate := memoryBatchTestStoredFact("Marco Rossi", "lavora_presso", "ACME SpA", "run-old")
	backend := newMemoryBatchFakeBackend(identity, memoryBatchTestState(held, duplicate))
	fold := memoryBatchTestUpsert("Marco Rossi", "works_at", "ACME SpA", "run-tidy")
	fold.Type = MemoryBatchSupersedeFact
	fold.Fact.TargetFactKey = duplicate.FactKey
	fold.Fact.ValidFrom = duplicate.ValidFrom.Add(time.Hour)

	result, err := applyMemoryBatch(
		context.Background(), memoryBatchTestActor(identity),
		MemoryBatchRequest{IdempotencyKey: "fold-1", Operations: []MemoryBatchOperation{fold}},
		now, defaultMemoryLimits, backend,
	)
	if err != nil {
		t.Fatalf("fold: %v", err)
	}
	if result.Operations[0].Superseded != 1 || result.Operations[0].FactKey != held.FactKey {
		t.Fatalf("result = %+v, want the held fact kept and one closed", result.Operations[0])
	}
	for _, fact := range backend.snapshot(identity).Facts {
		active := memoryBatchFactActive(fact, now)
		if fact.Fact.Predicate == "lavora_presso" && active {
			t.Fatalf("the named duplicate is still live: %+v", fact)
		}
		if fact.Fact.Predicate == "works_at" && !active {
			t.Fatalf("the held fact was closed: %+v", fact)
		}
	}
}

// Naming the fact the write already is closes nothing and says so.
func TestMemoryBatch_SupersedeNamingItselfIsRefused(t *testing.T) {
	const identity = "identity-a"
	held := memoryBatchTestStoredFact("Marco Rossi", "works_at", "ACME SpA", "run-old")
	backend := newMemoryBatchFakeBackend(identity, memoryBatchTestState(held))
	self := memoryBatchTestUpsert("Marco Rossi", "works_at", "ACME SpA", "run-tidy")
	self.Type = MemoryBatchSupersedeFact
	self.Fact.TargetFactKey = held.FactKey

	_, err := applyMemoryBatch(
		context.Background(), memoryBatchTestActor(identity),
		MemoryBatchRequest{IdempotencyKey: "self-1", Operations: []MemoryBatchOperation{self}},
		now, defaultMemoryLimits, backend,
	)
	var opErr *MemoryBatchError
	if !errors.As(err, &opErr) || opErr.Code != "target_not_found" {
		t.Fatalf("err = %v, want target_not_found", err)
	}
}
