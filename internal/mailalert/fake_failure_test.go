package mailalert

import (
	"context"
	"errors"
	"slices"
	"time"
)

// Fail, ClearFailing, FailAccounts and DeferTags keep what the Postgres ledger keeps, as it keeps
// it: the run of failures starts once, the alarm is claimed once, and an account that reads again is
// forgotten. FailAccounts shares accountState.advance with the store; the integration tests pin that
// logic on Postgres.
func (f *fakeLedger) Fail(_ context.Context, identityID string, now time.Time, after time.Duration, cause string) (Stretch, bool, error) {
	if identityID != tickOwner {
		return Stretch{}, false, errors.New("another identity's ledger")
	}
	if f.failFail != nil {
		return Stretch{}, false, f.failFail
	}
	if f.failing.IsZero() {
		f.failing, f.cause = now, cause
	}
	if f.alarmed || f.failing.After(now.Add(-after)) {
		return Stretch{}, false, nil
	}
	f.alarmed = true
	return Stretch{Since: f.failing, Cause: f.cause}, true, nil
}

func (f *fakeLedger) ClearFailing(_ context.Context, identityID string, causes []string) error {
	if identityID != tickOwner {
		return errors.New("another identity's ledger")
	}
	if f.cause == "" || slices.Contains(causes, f.cause) {
		f.failing, f.cause, f.alarmed = time.Time{}, "", false
	}
	return nil
}

func (f *fakeLedger) FailAccounts(_ context.Context, identityID string, now time.Time, after time.Duration, failing []string) ([]AccountAlarm, error) {
	if identityID != tickOwner {
		return nil, errors.New("another identity's ledger")
	}
	if f.failFailAccounts != nil {
		return nil, f.failFailAccounts
	}
	next, due := f.accounts.advance(failing, now, after)
	f.accounts = next
	return due, nil
}

func (f *fakeLedger) DeferTags(_ context.Context, identityID string, retryAt time.Time) error {
	if identityID != tickOwner {
		return errors.New("another identity's ledger")
	}
	f.deferred = append(f.deferred, retryAt)
	return nil
}
