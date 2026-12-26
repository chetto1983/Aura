package ingestsupervisor

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func (p *poolUnderTest) changesOf(i int) *ChangeRange {
	p.t.Helper()
	return p.launcher.specs[i].Changes
}

func wantRange(t *testing.T, got *ChangeRange, after, until int64) {
	t.Helper()
	if got == nil || *got != (ChangeRange{After: after, Until: until}) {
		t.Fatalf("changes = %+v, want (%d, %d]", got, after, until)
	}
}

func TestPoolSendsAChangesRunOverTheNewRowsAfterAGoodFullPass(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.changes.set(id, 2)
	p.reconcile()
	if p.changesOf(0) != nil {
		t.Fatal("the first run of an identity was not a full pass")
	}
	p.complete(0, nil)
	p.changes.set(id, 5)
	p.reconcile()
	wantRange(t, p.changesOf(1), 2, 5)
	p.complete(1, nil)
	p.changes.set(id, 9)
	p.reconcile()
	wantRange(t, p.changesOf(2), 5, 9)
}

func TestPoolRunsAFullPassAfterAFailedChangesRun(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.reconcile()
	p.complete(0, nil)
	p.changes.set(id, 3)
	p.reconcile()
	wantRange(t, p.changesOf(1), 0, 3)
	p.complete(1, errors.New("exit status 1"))
	p.changes.set(id, 4)
	p.reconcile()
	if p.starts() != 3 || p.changesOf(2) != nil {
		t.Fatalf("starts = %d, want a full pass after the failed changes run", p.starts())
	}
	p.complete(2, nil)
	p.changes.set(id, 6)
	p.reconcile()
	wantRange(t, p.changesOf(3), 4, 6)
}

func TestPoolAppliesWaitingChangesBeforeTheFullPassItsIntervalCalledFor(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.reconcile()
	p.complete(0, nil)
	p.clock.at = p.clock.at.Add(30 * time.Minute)
	p.changes.set(id, 3)
	p.reconcile()
	wantRange(t, p.changesOf(1), 0, 3)
	p.complete(1, nil)
	if p.starts() != 3 || p.changesOf(2) != nil {
		t.Fatalf("starts = %d, want the scheduled full pass right after the changes run", p.starts())
	}
}

func TestPoolRunsAFullPassAWholeIntervalLateEvenWithChangesWaiting(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.reconcile()
	p.complete(0, nil)
	p.clock.at = p.clock.at.Add(60 * time.Minute)
	p.changes.set(id, 3)
	p.reconcile()
	if p.starts() != 2 || p.changesOf(1) != nil {
		t.Fatal("an identity written to without pause never got its full pass")
	}
}

func TestPoolRunsAFullPassOnANewSpecEvenWithChangesWaiting(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.reconcile()
	p.complete(0, nil)
	p.s.routes.(*fakeRoutes).route.Space = "es1-fedcba9876543210"
	p.changes.set(id, 3)
	p.reconcile()
	if p.starts() != 2 || p.changesOf(1) != nil {
		t.Fatal("a new route ran as a changes run: the old space's vectors would stay")
	}
}

func TestPoolLaunchesNothingForANotificationItsLastRunCovered(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.changes.set(id, 4)
	p.reconcile()
	p.complete(0, nil)
	p.s.wake(id)
	p.s.dispatch(p.t.Context())
	if p.starts() != 1 || p.s.running != 0 || p.s.identities[id].woken {
		t.Fatalf("starts = %d, running = %d: a covered notification launched a run", p.starts(), p.s.running)
	}
}

func TestPoolResumesFromTheSavedPositionAfterARestart(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.changes.set(id, 7)
	p.reconcile()
	p.complete(0, nil)

	makeState(t, p.s.identities[id].spec)
	restarted := New(p.lister, p.s.resolver, p.s.routes, p.changes, p.launcher, p.s.options)
	restarted.now = p.clock.now
	stopRunsAtCleanup(t, restarted)
	p.changes.set(id, 9)
	if err := restarted.Reconcile(t.Context()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	wantRange(t, p.changesOf(1), 7, 9)
}

func TestPoolSavesThePositionOnlyAfterAGoodRunAndLeavesNoTemporaryFile(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.changes.set(id, 3)
	p.reconcile()
	path := positionPath(p.s.identities[id].spec)
	p.complete(0, errors.New("exit status 1"))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a failed run saved a position: %v", err)
	}
	p.clock.at = p.clock.at.Add(retryTicks * 15 * time.Second)
	p.reconcile()
	p.complete(1, nil)
	stored, err := readPositionFile(path)
	if err != nil || stored.Covered != 3 || !stored.FullPassAt.Equal(p.clock.at) {
		t.Fatalf("position = %+v, %v; want covered 3 at the full pass's start", stored, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if names := dirNames(entries); !slices.Equal(names, []string{positionFile}) {
		t.Fatalf("state directory holds %v, want only %s", names, positionFile)
	}
}

func TestPoolRunsAFullPassWhenTheSavedPositionCannotBeTrusted(t *testing.T) {
	for name, body := range map[string]string{
		"not json":          "{covered",
		"no fingerprint":    `{"covered": 7, "full_pass_at": "2026-12-26T09:00:00Z", "fingerprint": ""}`,
		"no full pass":      `{"covered": 7, "fingerprint": "` + strings.Repeat("ab", 32) + `"}`,
		"short fingerprint": `{"covered": 7, "full_pass_at": "2026-12-26T09:00:00Z", "fingerprint": "abcd"}`,
		"full pass in the future": `{"covered": 7, "full_pass_at": "2027-01-01T00:00:00Z", "fingerprint": "` +
			strings.Repeat("ab", 32) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			p := newPool(t, 1, 1)
			id := p.ids[0]
			path := filepath.Join(p.s.options.StateRoot, id, positionFile)
			makeState(t, ProcessSpec{StateDB: filepath.Join(filepath.Dir(path), "coco.db")})
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			p.changes.set(id, 9)
			p.reconcile()
			if p.changesOf(0) != nil || p.s.identities[id].covered != 0 {
				t.Fatal("a position nobody can vouch for sent a changes run")
			}
			if !strings.Contains(p.logs.String(), "a full pass runs") {
				t.Fatalf("the distrusted position was not logged: %q", p.logs.String())
			}
		})
	}
}

func TestEnvironmentNamesTheRunKindOverWhatTheParentInherited(t *testing.T) {
	inherited := []string{"AURA_INGEST_RUN=changes", "AURA_INGEST_CHANGES_AFTER=1", "AURA_INGEST_CHANGES_UNTIL=2"}
	spec := ProcessSpec{IdentityID: "u", StateDB: "/state/u/coco.db"}
	full := spec.Environment(inherited)
	if !slices.Contains(full, "AURA_INGEST_RUN=full") || slices.Contains(full, "AURA_INGEST_RUN=changes") {
		t.Fatalf("a full pass's environment = %v", full)
	}
	spec.Changes = &ChangeRange{After: 40, Until: 52}
	changes := spec.Environment(inherited)
	for _, want := range []string{"AURA_INGEST_RUN=changes", "AURA_INGEST_CHANGES_AFTER=40", "AURA_INGEST_CHANGES_UNTIL=52"} {
		if count := countEntries(changes, want); count != 1 {
			t.Fatalf("%s appears %d times in %v", want, count, changes)
		}
	}
	if slices.Contains(changes, "AURA_INGEST_CHANGES_AFTER=1") {
		t.Fatal("the inherited range survived")
	}
	if spec.fingerprint() != (ProcessSpec{IdentityID: "u", StateDB: "/state/u/coco.db"}).fingerprint() {
		t.Fatal("the run's range changed the identity's fingerprint")
	}
}

func TestPoolRunsAFullPassWhenThePositionOutlivedItsCocoIndexState(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.changes.set(id, 7)
	p.reconcile()
	p.complete(0, nil)

	restarted := New(p.lister, p.s.resolver, p.s.routes, p.changes, p.launcher, p.s.options)
	restarted.now = p.clock.now
	stopRunsAtCleanup(t, restarted)
	p.changes.set(id, 9)
	if err := restarted.Reconcile(t.Context()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if p.changesOf(1) != nil {
		t.Fatal("a changes run went to an identity whose CocoIndex state is gone")
	}
	if !strings.Contains(p.logs.String(), "no CocoIndex state beside it") {
		t.Fatalf("the missing state was not logged: %q", p.logs.String())
	}
}

func TestPoolCoversARunWithDocumentErrorsAndKeepsSendingChangesRuns(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.changes.set(id, 2)
	p.reconcile()
	p.complete(0, fmt.Errorf("%w: exit status 3", ErrDocumentErrors))
	p.changes.set(id, 4)
	p.reconcile()
	wantRange(t, p.changesOf(1), 2, 4)
	p.complete(1, fmt.Errorf("%w: exit status 3", ErrDocumentErrors))
	p.changes.set(id, 5)
	p.reconcile()
	wantRange(t, p.changesOf(2), 4, 5)
	if !strings.Contains(p.logs.String(), "some objects failed to index") {
		t.Fatalf("the document errors were not logged: %q", p.logs.String())
	}
}

func TestAFullPassBringsThePositionDownToTheSequenceThatExists(t *testing.T) {
	p := newPool(t, 1, 1)
	id := p.ids[0]
	p.changes.set(id, 50)
	p.reconcile()
	p.complete(0, nil)
	p.changes.set(id, 10) // the database came back from an older backup
	p.clock.at = p.clock.at.Add(30 * time.Minute)
	p.reconcile()
	p.complete(1, nil)
	p.changes.set(id, 12)
	p.reconcile()
	wantRange(t, p.changesOf(2), 10, 12)
}

func TestRunErrorKnowsTheDocumentErrorsExitFromAFailure(t *testing.T) {
	for code, want := range map[int]bool{exitDocumentErrors: true, 1: false} {
		err := exec.Command("sh", "-c", fmt.Sprintf("exit %d", code)).Run()
		if got := errors.Is(runError(err), ErrDocumentErrors); got != want {
			t.Errorf("exit %d: document errors = %v, want %v", code, got, want)
		}
	}
	if runError(nil) != nil {
		t.Error("a clean exit became an error")
	}
}

// The code is spelled twice in two languages. A drift turns every run with one broken file back
// into a failure, so the ingest's is read and compared, as objectstore's Studio suffix test does.
func TestExitDocumentErrorsMatchesTheIngest(t *testing.T) {
	file := filepath.Join("..", "..", "services", "ingest", "app.py")
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	match := regexp.MustCompile(`(?m)^EXIT_DOCUMENT_ERRORS = (\d+)\s*$`).FindSubmatch(source)
	if match == nil {
		t.Fatalf("%s no longer defines EXIT_DOCUMENT_ERRORS", file)
	}
	if got := string(match[1]); got != strconv.Itoa(exitDocumentErrors) {
		t.Fatalf("the ingest exits %s on document errors, the supervisor reads %d", got, exitDocumentErrors)
	}
}

func makeState(t *testing.T, spec ProcessSpec) {
	t.Helper()
	if err := os.MkdirAll(spec.StateDB, 0o700); err != nil {
		t.Fatal(err)
	}
}

func dirNames(entries []os.DirEntry) []string {
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func countEntries(env []string, want string) int {
	count := 0
	for _, entry := range env {
		if entry == want {
			count++
		}
	}
	return count
}
