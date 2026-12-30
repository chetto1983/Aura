package handlers

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/sidecardb"
)

// The team CRM's database sits in Aura's Postgres, so the nightly job dumps it too
// (docs/superpowers/plans/2026-12-05-crm-relaticle-serves-aura-identities.md, Task 3).

type recordedDumps struct {
	mu   sync.Mutex
	reqs []postgresDumpRequest
}

func (r *recordedDumps) dumper(failDatabase string) func(context.Context, postgresDumpRequest) error {
	return func(ctx context.Context, req postgresDumpRequest) error {
		r.mu.Lock()
		r.reqs = append(r.reqs, req)
		r.mu.Unlock()
		if req.Database == failDatabase {
			return errors.New("simulated pg_dump failure")
		}
		return writePostgresDump(ctx, req)
	}
}

func TestBackupRunDumpsTheCRMDatabaseAsItsOwnRole(t *testing.T) {
	dir := t.TempDir()
	setBackupEnv(t, dir)
	t.Setenv("AURA_CRM_DB_PASSWORD", "crm-secret")
	stale := filepath.Join(dir, "aura_crm-20200101T000000Z.dump")
	if err := os.WriteFile(stale, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}

	var got recordedDumps
	summary, err := fakePostgresHandler(got.dumper("")).Run(context.Background(), Job{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.reqs) != 2 {
		t.Fatalf("pg_dump ran %d times, want Aura's database and the CRM's", len(got.reqs))
	}
	crm := got.reqs[1]
	want := postgresDumpRequest{Host: "postgres", Port: "5432", User: "aura_crm", Password: "crm-secret", Database: "aura_crm"}
	crm.Dest = ""
	if crm != want {
		t.Fatalf("the CRM dump = %+v, want %+v", crm, want)
	}
	if !strings.Contains(summary, "backup postgres ok") || !strings.Contains(summary, "backup aura_crm ok") {
		t.Fatalf("the summary should name both dumps: %q", summary)
	}
	if !containsFileWith(dir, "postgres-", ".dump") || !containsFileWith(dir, "aura_crm-", ".dump") {
		t.Fatalf("want a postgres- and an aura_crm- dump in %s", dir)
	}
	if _, statErr := os.Stat(stale); !os.IsNotExist(statErr) {
		t.Fatal("a CRM dump older than the retention window should have been swept")
	}
}

func TestBackupRunWithoutTheCRMPasswordDumpsAuraOnly(t *testing.T) {
	dir := t.TempDir()
	setBackupEnv(t, dir)
	t.Setenv("AURA_CRM_DB_PASSWORD", "")

	var got recordedDumps
	summary, err := fakePostgresHandler(got.dumper("")).Run(context.Background(), Job{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.reqs) != 1 || got.reqs[0].Database != "aura" || strings.Contains(summary, "aura_crm") {
		t.Fatalf("with no CRM database, want one dump of aura, got %+v (%q)", got.reqs, summary)
	}
}

// A failing CRM dump must not cost the night's dump of Aura's own database, and it must not pass
// silently either.
func TestBackupRunACRMFailureKeepsAurasDumpAndFails(t *testing.T) {
	dir := t.TempDir()
	setBackupEnv(t, dir)
	t.Setenv("AURA_CRM_DB_PASSWORD", "crm-secret")

	var got recordedDumps
	_, err := fakePostgresHandler(got.dumper("aura_crm")).Run(context.Background(), Job{})
	if err == nil || !strings.Contains(err.Error(), "aura_crm") || !strings.Contains(err.Error(), "simulated pg_dump failure") {
		t.Fatalf("a failed CRM dump must fail the job and name the CRM, got %v", err)
	}
	if !containsFileWith(dir, "postgres-", ".dump") {
		t.Fatal("Aura's own dump should still have been promoted")
	}
	if containsFileWith(dir, "aura_crm-", ".dump") {
		t.Fatal("a failed CRM dump must not be promoted")
	}
}

// Aura's dump failing must not stop the CRM's.
func TestBackupRunAnAuraFailureStillDumpsTheCRM(t *testing.T) {
	dir := t.TempDir()
	setBackupEnv(t, dir)
	t.Setenv("AURA_CRM_DB_PASSWORD", "crm-secret")

	var got recordedDumps
	_, err := fakePostgresHandler(got.dumper("aura")).Run(context.Background(), Job{})
	if err == nil || !strings.Contains(err.Error(), "pg_dump failed") {
		t.Fatalf("a failed Aura dump must fail the job, got %v", err)
	}
	if !containsFileWith(dir, "aura_crm-", ".dump") {
		t.Fatal("the CRM's dump should still have been promoted")
	}
}

// The copy the move to the Go CRM took (deploy/aura-crm-cutover.sh) is the updater's to delete: the
// nightly retention leaves it alone however old it is.
func TestBackupRetentionLeavesTheCopyOfTheCutoverAlone(t *testing.T) {
	dir := t.TempDir()
	setBackupEnv(t, dir)
	t.Setenv("AURA_CRM_DB_PASSWORD", "crm-secret")
	old := time.Now().Add(-365 * 24 * time.Hour)
	kept := []string{"crm-before-go.dump", "crm-before-go-files.tar", "crm-before-go.counts"}
	for _, name := range append(kept, "aura_crm-20200101T000000Z.dump") {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}

	var got recordedDumps
	if _, err := fakePostgresHandler(got.dumper("")).Run(context.Background(), Job{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for _, name := range kept {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("the nightly backup touched %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "aura_crm-20200101T000000Z.dump")); !os.IsNotExist(err) {
		t.Error("the retention swept nothing, so this test proves nothing")
	}
}

// A second entry in the list is dumped under its own prefix, as its own role, with no other change.
func TestEverySidecarDatabaseIsBackedUp(t *testing.T) {
	dir := t.TempDir()
	setBackupEnv(t, dir)
	t.Setenv("AURA_CRM_DB_PASSWORD", "crm-secret")
	t.Setenv("AURA_TEST_SIDECAR_PASSWORD", `second "secret"`)
	t.Setenv("AURA_TEST_ABSENT_PASSWORD", "")

	var got recordedDumps
	handler := fakePostgresHandler(got.dumper(""))
	handler.sidecars = append(sidecardb.All(),
		sidecardb.Database{Name: "aura_second", PasswordEnv: "AURA_TEST_SIDECAR_PASSWORD", BackupPrefix: "second"},
		sidecardb.Database{Name: "aura_absent", PasswordEnv: "AURA_TEST_ABSENT_PASSWORD", BackupPrefix: "absent"})
	summary, err := handler.Run(context.Background(), Job{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.reqs) != 3 {
		t.Fatalf("pg_dump ran %d times, want Aura's database and the two installed sidecars'", len(got.reqs))
	}
	second := got.reqs[2]
	second.Dest = ""
	want := postgresDumpRequest{Host: "postgres", Port: "5432", User: "aura_second", Password: `second "secret"`, Database: "aura_second"}
	if second != want {
		t.Fatalf("the second sidecar's dump = %+v, want %+v", second, want)
	}
	if !strings.Contains(summary, "backup second ok") || !containsFileWith(dir, "second-", ".dump") || containsFileWith(dir, "absent-", ".dump") {
		t.Fatalf("want a second- dump and no absent- one in %s (%q)", dir, summary)
	}
}

func TestBackupRunWithAnEmptySidecarListDumpsAuraOnly(t *testing.T) {
	dir := t.TempDir()
	setBackupEnv(t, dir)
	t.Setenv("AURA_CRM_DB_PASSWORD", "crm-secret")

	var got recordedDumps
	handler := fakePostgresHandler(got.dumper(""))
	handler.sidecars = []sidecardb.Database{}
	if _, err := handler.Run(context.Background(), Job{}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got.reqs) != 1 {
		t.Fatalf("pg_dump ran %d times, want Aura's alone", len(got.reqs))
	}
}
