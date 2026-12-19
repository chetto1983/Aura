package mailalert

import (
	"context"
	"errors"
	"slices"
	"time"
)

// Fail, ClearFailing, NameAccounts and DeferTags keep what the Postgres ledger keeps, as it keeps it:
// the run of failures starts once, the alarm is claimed once, and an account that left the failing
// list is forgotten.
func (f *fakeLedger) Fail(_ context.Context, identityID string, now time.Time, after time.Duration) (bool, error) {
	if identityID != tickOwner {
		return false, errors.New("another identity's ledger")
	}
	if f.failFail != nil {
		return false, f.failFail
	}
	if f.failing.IsZero() {
		f.failing = now
	}
	if f.alarmed || f.failing.After(now.Add(-after)) {
		return false, nil
	}
	f.alarmed = true
	return true, nil
}

func (f *fakeLedger) ClearFailing(_ context.Context, identityID string) error {
	if identityID != tickOwner {
		return errors.New("another identity's ledger")
	}
	f.failing, f.alarmed = time.Time{}, false
	return nil
}

func (f *fakeLedger) NameAccounts(_ context.Context, identityID string, failing []string) ([]string, error) {
	if identityID != tickOwner {
		return nil, errors.New("another identity's ledger")
	}
	var added []string
	for _, a := range failing {
		if !slices.Contains(f.named, a) {
			added = append(added, a)
		}
	}
	f.named = slices.Clone(failing)
	return added, nil
}

func (f *fakeLedger) DeferTags(_ context.Context, identityID string, retryAt time.Time) error {
	if identityID != tickOwner {
		return errors.New("another identity's ledger")
	}
	f.deferred = append(f.deferred, retryAt)
	return nil
}
