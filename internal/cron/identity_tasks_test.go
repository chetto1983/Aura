package cron

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

// systemKinds are what retireLegacyLocalIdentity hands to the operator's identity on enrolment,
// and the two backups a person can schedule under theirs. None of them is that person's to stop.
var systemKinds = []TaskKind{
	KindIdentityPurge, KindRetentionSweep, KindSandboxReap, KindShareExpirySweep, KindSkillTTLSweep,
	KindObservabilityCheck, KindMemoryEmbedBackfill, KindMemoryMentionLink,
	KindBackupPostgres, KindBackupObjects,
}

func TestAnIdentityTaskTheDeactivationStopsIsOneThePersonCouldStop(t *testing.T) {
	t.Parallel()
	for _, kind := range systemKinds {
		if slices.Contains(IdentityTaskKinds(), string(kind)) || IsCancellableKind(kind) {
			t.Errorf("%s would stop with its owner", kind)
		}
	}
	for _, kind := range []TaskKind{KindReminder, KindAgentJob} {
		if !slices.Contains(IdentityTaskKinds(), string(kind)) || !IsCancellableKind(kind) {
			t.Errorf("%s would outlive its owner", kind)
		}
	}
}

func TestStoreFakeIdentityTasksBindTheIdentity(t *testing.T) {
	t.Parallel()
	// A deactivation pauses what can pause; its message tasks are cancelled instead (decision 37).
	for name, c := range map[string]struct {
		call  func(*Store) error
		kinds []string
	}{
		"pause":  {func(s *Store) error { return s.PauseIdentityTasks(context.Background(), "owner") }, identityKindsWithout(KindMessage)},
		"delete": {func(s *Store) error { return s.DeleteIdentityTasks(context.Background(), "owner") }, IdentityTaskKinds()},
	} {
		f := &cronFakeDBTX{queryRowVal: &cronFakeRow{values: []any{int64(0)}}}
		if err := c.call(storeWithFake(f)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		first := f.calls[0]
		if len(first.args) != 2 || first.args[0] != "owner" {
			t.Fatalf("%s bound %+v", name, first.args)
		}
		if !slices.Equal(first.args[1].([]string), c.kinds) {
			t.Fatalf("%s is not scoped to what a person scheduled: %+v", name, first.args[1])
		}
		if !strings.Contains(first.sql, "identity_id = $1") || !strings.Contains(first.sql, "kind = ANY($2") {
			t.Fatalf("%s is not scoped to the identity's own kinds: %s", name, first.sql)
		}
	}
}

// The purge's tasks leave their runs behind with no task: the same method prunes them, for that
// identity alone and every one that ended, with no daemon clock to skew against the database's.
func TestStoreFakeDeleteIdentityTasksPrunesTheirRuns(t *testing.T) {
	t.Parallel()
	f := &cronFakeDBTX{queryRowVal: &cronFakeRow{values: []any{int64(2)}}}
	if err := storeWithFake(f).DeleteIdentityTasks(context.Background(), "owner"); err != nil {
		t.Fatalf("DeleteIdentityTasks: %v", err)
	}
	if len(f.calls) != 2 || !strings.Contains(f.calls[1].sql, "prune_ended_runs") {
		t.Fatalf("the purge did not prune the runs: %+v", f.calls)
	}
	identity, until := f.calls[1].args[0].(pgtype.Text), f.calls[1].args[1].(pgtype.Timestamptz)
	if !identity.Valid || identity.String != "owner" {
		t.Errorf("pruned identity = %+v, want owner alone", identity)
	}
	if !until.Valid || until.InfinityModifier != pgtype.Infinity {
		t.Errorf("pruned up to %+v, want infinity", until)
	}
}

// An empty identity prunes nobody's runs: a NULL would mean every identity's.
func TestStoreFakeDeleteIdentityTasksOfAnEmptyIdentityPrunesNoOneElse(t *testing.T) {
	t.Parallel()
	f := &cronFakeDBTX{queryRowVal: &cronFakeRow{values: []any{int64(0)}}}
	if err := storeWithFake(f).DeleteIdentityTasks(context.Background(), ""); err != nil {
		t.Fatalf("DeleteIdentityTasks: %v", err)
	}
	if identity := f.calls[1].args[0].(pgtype.Text); !identity.Valid {
		t.Fatal("an empty identity was bound as NULL, which prunes every identity's runs")
	}
}

func TestStoreFakeDeleteIdentityTasksWrapsAPruneError(t *testing.T) {
	t.Parallel()
	f := &cronFakeDBTX{queryRowVal: &cronFakeRow{scanErr: errDB}}
	if err := storeWithFake(f).DeleteIdentityTasks(context.Background(), "owner"); !errors.Is(err, errDB) {
		t.Fatalf("delete = %v, want the prune's error", err)
	}
}

func TestStoreFakeIdentityTasksWrapTheError(t *testing.T) {
	t.Parallel()
	s := storeWithFake(&cronFakeDBTX{execErr: errDB})
	if err := s.PauseIdentityTasks(context.Background(), "owner"); !errors.Is(err, errDB) {
		t.Fatalf("pause = %v", err)
	}
	if err := s.DeleteIdentityTasks(context.Background(), "owner"); !errors.Is(err, errDB) {
		t.Fatalf("delete = %v", err)
	}
}
