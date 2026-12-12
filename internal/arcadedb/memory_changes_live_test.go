//go:build arcadedb_integration

package arcadedb

import (
	"context"
	"testing"
	"time"
)

// The range operators coerce the bound RFC3339 text to a DATETIME on the server, which no fake
// shows, so the check is asked of a real one at each step of a memory's life.
func TestFactsChangedSinceLive(t *testing.T) {
	client := disposableMemoryClient(t)
	ctx := context.Background()
	learned := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	closed := learned.Add(time.Hour)
	want := func(step string, since time.Time, want bool) {
		t.Helper()
		got, err := client.factsChangedSince(ctx, since)
		if err != nil || got != want {
			t.Errorf("%s: changed = %v, %v, want %v", step, got, err, want)
		}
	}

	want("an empty memory", time.Time{}, false)

	fact := mergeFact("TidyDuplicate", "works_at", "TidyCompany", "TidyDuplicate works at TidyCompany.")
	if _, err := client.UpsertFact(ctx, fact, learned); err != nil {
		t.Fatalf("UpsertFact: %v", err)
	}
	want("any fact at all", time.Time{}, true)
	want("learned after the last run", learned.Add(-time.Minute), true)
	want("learned before the last run", learned.Add(time.Minute), false)
	want("learned in the second the last run ended", learned, false)

	if _, err := client.Command(ctx, "UPDATE FACT SET expired_at = :closed WHERE statement = :statement",
		map[string]any{"closed": closed.Format(time.RFC3339), "statement": fact.Statement}); err != nil {
		t.Fatalf("close the fact: %v", err)
	}
	want("only closed after the last run", learned.Add(time.Minute), true)
	want("closed before the last run", closed.Add(time.Minute), false)

	if _, err := client.UpsertFact(ctx, mergeFact("TidySurvivor", "knows", "TidyFriend", "TidySurvivor knows TidyFriend."), closed); err != nil {
		t.Fatalf("UpsertFact: %v", err)
	}
	if _, err := client.MergeEntities(ctx, "TidyDuplicate", "TidySurvivor"); err != nil {
		t.Fatalf("MergeEntities: %v", err)
	}
	want("only merged after the last run", closed.Add(time.Minute), false)
}
