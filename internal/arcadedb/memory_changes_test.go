package arcadedb

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestFactsChangedSinceAsksOnlyATenantThatHasAMemory(t *testing.T) {
	database, err := DatabaseFor(tenantA)
	if err != nil {
		t.Fatalf("DatabaseFor: %v", err)
	}
	server := newTenantServer(t, map[string]bool{}, map[string]int{})
	walk := testBackfill(t, server, staticRoster{}, nil)
	changed, err := walk.FactsChangedSince(context.Background(), tenantA, time.Time{})
	if err != nil || changed {
		t.Fatalf("no database: changed = %v, %v, want false", changed, err)
	}

	server.provisioned[database] = true
	since := time.Date(2026, 12, 6, 2, 0, 9, 500, time.UTC)
	for name, c := range map[string]struct {
		since time.Time
		want  string
	}{
		"since a run":      {since, "WHERE created_at > :since OR expired_at > :since"},
		"never ran before": {time.Time{}, "SELECT @rid FROM FACT LIMIT 1"},
	} {
		changed, err := walk.FactsChangedSince(context.Background(), tenantA, c.since)
		if err != nil || !changed {
			t.Errorf("%s: changed = %v, %v, want the row the server answered to count", name, changed, err)
		}
		if last := server.statements[len(server.statements)-1]; !strings.HasPrefix(last, database+": ") || !strings.Contains(last, c.want) {
			t.Errorf("%s: statement %q, want %q on %s", name, last, c.want, database)
		}
	}
}

func TestFactsChangedSinceRefusesWhatItCannotAnswer(t *testing.T) {
	var none *TenantBackfill
	if _, err := none.FactsChangedSince(context.Background(), tenantA, time.Time{}); err == nil {
		t.Error("an unconfigured memory read as unchanged")
	}
	server := newTenantServer(t, map[string]bool{}, map[string]int{})
	if _, err := testBackfill(t, server, staticRoster{}, nil).FactsChangedSince(context.Background(), "not-a-uuid", time.Time{}); err == nil {
		t.Error("an identity with no possible database read as unchanged")
	}
}
