//go:build arcadedb_integration

// Live proof that a supersede still closes when the fact it writes is already held: a
// duplicate under a second predicate folds onto the held fact. Until 2026-12-11 the
// attach branch of UpsertFact returned before the supersede, answering superseded 0 and
// closing nothing (verification/2026-12-11-memory-tidy-model-in-the-loop.md).
//
// Run: go test -tags arcadedb_integration ./internal/arcadedb/
package arcadedb

import (
	"context"
	"testing"
	"time"
)

func liveFactKey(t *testing.T, client *Client, subject, predicate, object string) string {
	t.Helper()
	hits, err := client.FactsAbout(context.Background(), subject, predicate, 10, time.Time{}, FactsAboutDirect)
	if err != nil {
		t.Fatalf("FactsAbout: %v", err)
	}
	hit, ok := findByObject(hits, object)
	if !ok || hit.FactKey == "" {
		t.Fatalf("no live %s %s %s: %+v", subject, predicate, object, hits)
	}
	return hit.FactKey
}

func heldAndDuplicate(t *testing.T, client *Client, subject, runID string, at time.Time) (object, duplicateKey string) {
	t.Helper()
	object = subject + "_ACME"
	source := FactSource{RunID: runID, WriterRole: WriterParent}
	write(t, client, Fact{Subject: subject, Predicate: "works_at", Object: object,
		Statement: subject + " works at ACME.", Source: source, ValidFrom: at}, at)
	write(t, client, Fact{Subject: subject, Predicate: "lavora_presso", Object: object,
		Statement: subject + " lavora presso ACME.", Source: source, ValidFrom: at}, at)
	return object, liveFactKey(t, client, subject, "lavora_presso", object)
}

func TestSupersedeOntoAHeldFactClosesTheNamedDuplicate(t *testing.T) {
	client := integrationClient(t)
	subject, runID := isolate(t, client)
	now := time.Now()
	object, duplicateKey := heldAndDuplicate(t, client, subject, runID, now.Add(-time.Hour))
	heldKey := liveFactKey(t, client, subject, "works_at", object)

	written, err := client.UpsertFact(context.Background(), Fact{
		Subject: subject, Predicate: "works_at", Object: object, Statement: subject + " works at ACME.",
		Source:     FactSource{RunID: runID + "-tidy", WriterRole: WriterParent},
		Supersedes: true, TargetFactKey: duplicateKey,
	}, now)
	if err != nil {
		t.Fatalf("UpsertFact: %v", err)
	}
	if written.Refused || written.Superseded != 1 {
		t.Fatalf("written = %+v, want the duplicate closed", written)
	}
	hits, err := client.FactsAbout(context.Background(), subject, "", 10, time.Time{}, FactsAboutDirect)
	if err != nil {
		t.Fatalf("FactsAbout: %v", err)
	}
	if len(hits) != 1 || hits[0].Predicate != "works_at" || hits[0].FactKey != heldKey {
		t.Fatalf("live facts = %+v, want only the held works_at", hits)
	}
}

func TestSupersedeNamingTheHeldFactItselfIsRefused(t *testing.T) {
	client := integrationClient(t)
	subject, runID := isolate(t, client)
	now := time.Now()
	object, _ := heldAndDuplicate(t, client, subject, runID, now.Add(-time.Hour))
	heldKey := liveFactKey(t, client, subject, "works_at", object)

	written, err := client.UpsertFact(context.Background(), Fact{
		Subject: subject, Predicate: "works_at", Object: object, Statement: subject + " works at ACME.",
		Source:     FactSource{RunID: runID, WriterRole: WriterParent},
		Supersedes: true, TargetFactKey: heldKey,
	}, now)
	if err != nil {
		t.Fatalf("UpsertFact: %v", err)
	}
	if !written.Refused || written.Superseded != 0 {
		t.Fatalf("written = %+v, want a refusal", written)
	}
	if got := liveFactKey(t, client, subject, "works_at", object); got != heldKey {
		t.Fatalf("held fact key moved: %s -> %s", heldKey, got)
	}
}

// A replayed correction with no fact_key stays idempotent: the value is already the only
// current one, so there is nothing to close and nothing to refuse.
func TestReplayedSupersedeWithNothingElseToCloseIsANoOp(t *testing.T) {
	client := integrationClient(t)
	subject, runID := isolate(t, client)
	now := time.Now()
	fact := Fact{Subject: subject, Predicate: "lives_in", Object: subject + "_Milano",
		Statement: subject + " lives in Milano.", Source: FactSource{RunID: runID, WriterRole: WriterParent},
		ValidFrom: now.Add(-time.Hour)}
	write(t, client, fact, now.Add(-time.Hour))

	fact.Supersedes = true
	written, err := client.UpsertFact(context.Background(), fact, now)
	if err != nil {
		t.Fatalf("UpsertFact: %v", err)
	}
	if written.Refused || written.Superseded != 0 {
		t.Fatalf("written = %+v, want a clean replay", written)
	}
}
