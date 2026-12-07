package assets

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/objectstore"
)

// A trash whose record and rows reached the trash, with only the old bytes left behind, keeps
// its entry: clearing the mark would strand the record under the trash, out of every list and
// every sweep.
func TestATrashThatLeavesItsSourceKeepsTheEntry(t *testing.T) {
	browser, store := trashFixture(t, "chat/a.pdf")
	browser.Objects = &failingDeletes{FakeStore: browser.Objects.(*objectstore.FakeStore), n: 1}
	if _, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf"); err == nil {
		t.Fatal("the failed removal of the source was not reported")
	}
	if _, err := store.Trashed(t.Context(), "owner-1", "r1"); err != nil {
		t.Fatalf("the entry went with the failure: %v", err)
	}
	sweep := TrashSweep{Browser: browser, Identities: identityList{"owner-1"}}
	if purged, err := sweep.SweepExpired(t.Context(), trashNow.Add(31*24*time.Hour)); err != nil || purged != 1 {
		t.Fatalf("sweep = %d, %v; want the entry purged", purged, err)
	}
}

// A restore that put the document back, with only the trashed copy left behind, is a restore.
func TestARestoreThatLeavesTheTrashedCopyIsARestore(t *testing.T) {
	browser, store := trashFixture(t, "chat/a.pdf")
	trashed, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	browser.Objects = &failingDeletes{FakeStore: browser.Objects.(*objectstore.FakeStore), n: 1}
	logs := captureWarnings(t)
	if key, err := browser.Restore(t.Context(), "owner-1", trashed.RecordID); err != nil || key != "chat/a.pdf" {
		t.Fatalf("restore = %q, %v; want chat/a.pdf", key, err)
	}
	if cleared := store.ids("clear"); !slices.Equal(cleared, []string{trashed.RecordID}) {
		t.Fatalf("cleared marks = %v, want the restored record's", cleared)
	}
	if !strings.Contains(logs.String(), "a restore left the trashed bytes behind") {
		t.Fatalf("the stray trashed copy was not logged: %q", logs.String())
	}
}

func TestRestoreRefusesAnOriginalKeyInAurasStorage(t *testing.T) {
	browser, store := trashFixture(t)
	// A record that names Aura's own storage reaches the trash only by another road: mark and
	// move it there through the store itself.
	trashed, err := store.MarkTrashed(t.Context(), "owner-1", "identity/owner-1/asset/x/original", "", trashNow, trashNow)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Move(t.Context(), "owner-1", trashed.OriginalKey, trashed.TrashKey); err != nil {
		t.Fatal(err)
	}
	if _, err := browser.Restore(t.Context(), "owner-1", trashed.RecordID); !errors.Is(err, ErrReservedPrefix) {
		t.Fatalf("restore into Aura's storage = %v, want ErrReservedPrefix", err)
	}
}

// A purge that removed the bytes and failed before the record leaves an entry with nothing to
// restore: the restore finishes the purge and says the document is gone.
func TestRestoreAfterAHalfPurgeFinishesIt(t *testing.T) {
	browser, store := trashFixture(t, "chat/a.pdf")
	trashed, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if err := browser.Objects.Delete(t.Context(), objectstore.ObjectRef{Bucket: "aura-assets", Key: trashed.TrashKey}); err != nil {
		t.Fatal(err)
	}
	if _, err := browser.Restore(t.Context(), "owner-1", trashed.RecordID); !errors.Is(err, docfields.ErrNotFound) {
		t.Fatalf("restore of purged bytes = %v, want ErrNotFound", err)
	}
	if _, err := store.Trashed(t.Context(), "owner-1", trashed.RecordID); !errors.Is(err, docfields.ErrNotFound) {
		t.Fatalf("the half-done purge was not finished: %v", err)
	}
}

func TestTheSweepSkipsAnEntryRestoredSinceItsList(t *testing.T) {
	browser, store := trashFixture(t, "chat/a.pdf")
	trashed, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := browser.Restore(t.Context(), "owner-1", trashed.RecordID); err != nil {
		t.Fatal(err)
	}
	sweep := TrashSweep{Browser: browser, Identities: identityList{"owner-1"}}
	store.listed = []docfields.TrashedDocument{trashed}
	if purged, err := sweep.SweepExpired(t.Context(), trashNow.Add(31*24*time.Hour)); err != nil || purged != 0 {
		t.Fatalf("sweep = %d, %v; want nothing purged and no error", purged, err)
	}
	if got := allKeys(t, browser); !slices.Equal(got, []string{"chat/a.pdf"}) {
		t.Fatalf("keys = %v, want the restored document untouched", got)
	}
}

// Two restores of one entry, an undo toast and the Trash view: one restores, the other finds it
// gone. Interleaved, the second would carry the record onto the key the first had just filled,
// and the carry drops what it lands on.
func TestTwoRestoresOfOneEntryRestoreItOnce(t *testing.T) {
	browser, store := trashFixture(t, "chat/a.pdf")
	trashed, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { _, errs[i] = browser.Restore(t.Context(), "owner-1", trashed.RecordID) })
	}
	wg.Wait()
	ok, gone := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, docfields.ErrNotFound):
			gone++
		default:
			t.Fatalf("restore = %v", err)
		}
	}
	if ok != 1 || gone != 1 {
		t.Fatalf("restores: %d done, %d gone; want one of each", ok, gone)
	}
	if moves := countPrefix(store.recorded(), "move owner-1 "+trashed.TrashKey); moves != 1 {
		t.Fatalf("the record was carried back %d times, want once: %v", moves, store.recorded())
	}
}

func countPrefix(calls []string, prefix string) int {
	n := 0
	for _, c := range calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

// The library lists a trashed document until the next ingest scan; trashing that row again
// finds nothing and writes no record.
func TestTrashingAGoneKeyWritesNoRecord(t *testing.T) {
	browser, store := trashFixture(t, "chat/a.pdf")
	if _, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf"); err != nil {
		t.Fatal(err)
	}
	if _, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf"); !errors.Is(err, docfields.ErrNotFound) {
		t.Fatalf("second trash = %v, want ErrNotFound", err)
	}
	if marks := store.ids("mark"); len(marks) != 1 || len(store.trash(t)) != 1 {
		t.Fatalf("marks = %v, want only the first trash's", marks)
	}
}
