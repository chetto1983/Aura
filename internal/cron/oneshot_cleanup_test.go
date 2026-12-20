package cron

// oneshot_cleanup_test.go covers the settled one-shot delete without a database: the store
// wrapper's rows-affected projection, the int4 clamp on the retry bound, the error wrap, and
// the tick treating a failed delete or prune as housekeeping rather than a failed tick, and the
// 48-hour bound of the orphan-run prune. The delete and the prune themselves are proven against
// Postgres in store_oneshot_test.go and store_run_history_integration_test.go.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestStoreFakeDeleteSettledOneShotsReturnsDeletedCount(t *testing.T) {
	t.Parallel()
	f := &cronFakeDBTX{execTag: pgconn.NewCommandTag("DELETE 2")}
	n, err := storeWithFake(f).DeleteSettledOneShots(context.Background(), 3)
	if err != nil {
		t.Fatalf("DeleteSettledOneShots: %v", err)
	}
	if n != 2 {
		t.Fatalf("deleted = %d, want 2", n)
	}
	if bound, ok := f.gotArgs[0].(int32); !ok || bound != 3 {
		t.Fatalf("the attempt bound must bind verbatim, got %v", f.gotArgs[0])
	}
}

func TestStoreFakeDeleteSettledOneShotsClampsTheBound(t *testing.T) {
	t.Parallel()
	for _, bound := range []int{0, -4, int(^uint(0) >> 1)} {
		f := &cronFakeDBTX{}
		if _, err := storeWithFake(f).DeleteSettledOneShots(context.Background(), bound); err != nil {
			t.Fatalf("DeleteSettledOneShots(%d): %v", bound, err)
		}
		if got := f.gotArgs[0].(int32); got != 1 {
			t.Errorf("bound %d must clamp to 1, got %d", bound, got)
		}
	}
}

func TestStoreFakeDeleteSettledOneShotsWrapsTheDBError(t *testing.T) {
	t.Parallel()
	f := &cronFakeDBTX{execErr: errDB}
	if _, err := storeWithFake(f).DeleteSettledOneShots(context.Background(), 3); !errors.Is(err, errDB) {
		t.Fatalf("DeleteSettledOneShots must wrap the DB error, got %v", err)
	}
}

func TestStoreFakePruneOrphanRunsKeeps48Hours(t *testing.T) {
	t.Parallel()
	f := &cronFakeDBTX{queryRowVal: &cronFakeRow{values: []any{int64(4)}}}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	n, err := storeWithFake(f).PruneOrphanRuns(context.Background(), now)
	if err != nil {
		t.Fatalf("PruneOrphanRuns: %v", err)
	}
	if n != 4 {
		t.Fatalf("pruned = %d, want 4", n)
	}
	identity, until := f.gotArgs[0].(pgtype.Text), f.gotArgs[1].(pgtype.Timestamptz)
	if identity.Valid {
		t.Errorf("the tick prunes every identity, bound %+v", identity)
	}
	if want := now.Add(-48 * time.Hour); !until.Valid || !until.Time.Equal(want) {
		t.Errorf("pruned up to %v, want %v", until.Time, want)
	}
}

func TestStoreFakePruneOrphanRunsWrapsTheDBError(t *testing.T) {
	t.Parallel()
	f := &cronFakeDBTX{queryRowVal: &cronFakeRow{scanErr: errDB}}
	if _, err := storeWithFake(f).PruneOrphanRuns(context.Background(), time.Now()); !errors.Is(err, errDB) {
		t.Fatalf("PruneOrphanRuns must wrap the DB error, got %v", err)
	}
}

// Housekeeping never costs the tick: a failed delete still lets the prune run, and a failed
// prune is a WARN.
func TestTickSurvivesAFailedOneShotDeleteAndPrune(t *testing.T) {
	f := &cronFakeDBTX{queryRows: &cronFakeRows{}, execErr: errDB, queryRowVal: &cronFakeRow{scanErr: errDB}}
	s := NewScheduler(nil, storeWithFake(f), SchedulerConfig{MaxConcurrent: 1, TickInterval: time.Second})
	if err := s.tick(context.Background()); err != nil {
		t.Fatalf("a failed one-shot delete or prune must not fail the tick, got %v", err)
	}
	var deleted, pruned bool
	for _, c := range f.calls {
		deleted = deleted || strings.Contains(c.sql, "DeleteSettledOneShots")
		pruned = pruned || strings.Contains(c.sql, "PruneEndedRuns")
	}
	if !deleted || !pruned {
		t.Fatalf("the tick ran delete=%v prune=%v; statements: %+v", deleted, pruned, f.calls)
	}
}
