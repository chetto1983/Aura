package mailalert

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/db/sqlc"
)

// Fail notes the failing tick and claims the alarm in one transaction, and returns the stretch it
// belongs to when it claims it. The claim is an UPDATE that re-checks its WHERE on the row's latest
// version, so two ticks racing tell the alarm once between them, and one that crashed after the claim
// lost it rather than telling it twice. A stretch begun before 0182 kept no cause: it is told as
// this tick's.
func (s *Store) Fail(ctx context.Context, identityID string, now time.Time, after time.Duration, cause string) (Stretch, bool, error) {
	var stretch Stretch
	alarm := false
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		if err := q.MarkMailAlertFailing(ctx, sqlc.MarkMailAlertFailingParams{IdentityID: id, Now: pgTime(now), Cause: cause}); err != nil {
			return err
		}
		claimed, err := q.ClaimMailAlertFailingAlarm(ctx, sqlc.ClaimMailAlertFailingAlarmParams{IdentityID: id, Due: pgTime(now.Add(-after))})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		stretch, alarm = Stretch{Since: claimed.FailingSince.Time, Cause: cause}, true
		if claimed.FailingCause.Valid {
			stretch.Cause = claimed.FailingCause.String
		}
		return nil
	})
	if err != nil {
		return Stretch{}, false, err
	}
	return stretch, alarm, nil
}

// ClearFailing ends the stretch of failures if it began with one of causes, so a later one counts
// its hour from its own start.
func (s *Store) ClearFailing(ctx context.Context, identityID string, causes []string) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		return q.ClearMailAlertFailing(ctx, sqlc.ClearMailAlertFailingParams{IdentityID: id, Causes: causes})
	})
}

// accountState is the accounts that cannot be read, each since when, and those already named.
type accountState struct {
	Failing map[string]time.Time
	Alarmed []string
}

// advance is the state after a tick that could not read the accounts in failing: an account keeps
// the start it had, or starts now; one that reads again is forgotten, named or not; and one whose
// start is at least after old and not named yet is returned, and named. The result is sorted, so the
// same state is always written the same way.
func (st accountState) advance(failing []string, now time.Time, after time.Duration) (accountState, []AccountAlarm) {
	next := accountState{Failing: map[string]time.Time{}}
	var due []AccountAlarm
	for _, a := range failing {
		since, known := st.Failing[a]
		if !known {
			since = now
		}
		next.Failing[a] = since
		switch {
		case slices.Contains(st.Alarmed, a):
			next.Alarmed = append(next.Alarmed, a)
		case now.Sub(since) >= after:
			next.Alarmed = append(next.Alarmed, a)
			due = append(due, AccountAlarm{Account: a, Since: since})
		}
	}
	sort.Strings(next.Alarmed)
	sort.Slice(due, func(i, j int) bool { return due[i].Account < due[j].Account })
	return next, due
}

func (st accountState) marshal() ([]byte, error) {
	wire := make(map[string]string, len(st.Failing))
	for a, since := range st.Failing {
		wire[a] = since.UTC().Format(time.RFC3339Nano)
	}
	return json.Marshal(wire)
}

func unmarshalAccountState(failing []byte, alarmed []string) (accountState, error) {
	var wire map[string]string
	if err := json.Unmarshal(failing, &wire); err != nil {
		return accountState{}, err
	}
	st := accountState{Failing: make(map[string]time.Time, len(wire)), Alarmed: alarmed}
	for a, text := range wire {
		since, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return accountState{}, err
		}
		st.Failing[a] = since
	}
	return st, nil
}

// FailAccounts keeps the accounts that cannot be read with their own start, and returns those whose
// hour has run out and that were not named yet, in one transaction on the locked settings row.
func (s *Store) FailAccounts(ctx context.Context, identityID string, now time.Time, after time.Duration, failing []string) ([]AccountAlarm, error) {
	var due []AccountAlarm
	err := s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		old := accountState{Failing: map[string]time.Time{}}
		row, err := q.LockMailAlertAccountFailures(ctx, id)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			if old, err = unmarshalAccountState(row.AccountFailing, row.AlarmedAccounts); err != nil {
				return err
			}
		}
		var next accountState
		next, due = old.advance(failing, now, after)
		if len(old.Failing) == 0 && len(next.Failing) == 0 {
			return nil
		}
		wire, err := next.marshal()
		if err != nil {
			return err
		}
		alarmed := next.Alarmed
		if alarmed == nil {
			alarmed = []string{}
		}
		return q.SetMailAlertAccountFailures(ctx, sqlc.SetMailAlertAccountFailuresParams{IdentityID: id, AccountFailing: wire, AlarmedAccounts: alarmed})
	})
	if err != nil {
		return nil, err
	}
	return due, nil
}

// DeferTags makes the day's tag pass due again at retryAt: a pass that failed is not stamped as
// read, but it is not run again at the next tick either.
func (s *Store) DeferTags(ctx context.Context, identityID string, retryAt time.Time) error {
	return s.tx(ctx, identityID, func(q *sqlc.Queries, id pgtype.UUID) error {
		return q.StampMailAlertTagsAt(ctx, sqlc.StampMailAlertTagsAtParams{IdentityID: id, At: pgTime(retryAt.Add(-tagPassEvery))})
	})
}
