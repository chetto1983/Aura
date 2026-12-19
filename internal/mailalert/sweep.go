package mailalert

import (
	"context"
	"errors"
	"time"
)

// Roster lists the identities the sweep visits.
type Roster interface {
	IdentityIDs(ctx context.Context) ([]string, error)
}

// Pruner forgets an identity's ledger rows of mail received before before, and counts them.
// *Store satisfies it.
type Pruner interface {
	Prune(ctx context.Context, identityID string, before time.Time) (int, error)
}

// LedgerSweep forgets, for every identity, the ledger rows past ledgerKeep. It is the nightly
// retention job's, not a tick's: a person whose alerts are off has no tick, and their rows hold a
// sender, a subject and a lead. The ledger is fail-closed under aura_app, so it binds each identity
// in turn.
type LedgerSweep struct {
	Ledger     Pruner
	Identities Roster
}

// SweepExpired prunes each identity. One that fails does not stop the others: what it left goes on
// the next run.
func (s LedgerSweep) SweepExpired(ctx context.Context, now time.Time) (int, error) {
	ids, err := s.Identities.IdentityIDs(ctx)
	if err != nil {
		return 0, err
	}
	pruned := 0
	var failures []error
	for _, id := range ids {
		n, err := s.Ledger.Prune(ctx, id, now.Add(-ledgerKeep))
		pruned += n
		if err != nil {
			failures = append(failures, err)
		}
	}
	return pruned, errors.Join(failures...)
}
