package mailalert

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

type fakeRoster struct {
	ids []string
	err error
}

func (r fakeRoster) IdentityIDs(context.Context) ([]string, error) { return r.ids, r.err }

// fakePruner forgets per identity what pruned holds, or fails the identities in failing.
type fakePruner struct {
	pruned  map[string]int
	failing map[string]error
	before  []time.Time
	visited []string
}

func (p *fakePruner) Prune(_ context.Context, identityID string, before time.Time) (int, error) {
	p.visited = append(p.visited, identityID)
	p.before = append(p.before, before)
	return p.pruned[identityID], p.failing[identityID]
}

// T1 m6: every identity's rows past sixty days go on the nightly sweep, an identity whose alerts
// are off included, and one that fails does not keep the others' rows.
func TestTheSweepForgetsEveryIdentitysOldMail(t *testing.T) {
	now := fixedNow()
	broken := errors.New("postgres is down")
	ledger := &fakePruner{pruned: map[string]int{"off": 3, "on": 1}, failing: map[string]error{"broken": broken}}
	sweep := LedgerSweep{Ledger: ledger, Identities: fakeRoster{ids: []string{"off", "broken", "on"}}}
	n, err := sweep.SweepExpired(context.Background(), now)
	if n != 4 || !errors.Is(err, broken) || !slices.Equal(ledger.visited, []string{"off", "broken", "on"}) {
		t.Fatalf("pruned %d, err %v, visited %v", n, err, ledger.visited)
	}
	for _, before := range ledger.before {
		if !before.Equal(now.Add(-60 * 24 * time.Hour)) {
			t.Fatalf("pruned before %v, want sixty days before %v", before, now)
		}
	}
	if _, err := (LedgerSweep{Ledger: ledger, Identities: fakeRoster{err: broken}}).SweepExpired(context.Background(), now); !errors.Is(err, broken) {
		t.Fatalf("a roster that cannot be read: %v", err)
	}
}
