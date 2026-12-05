package assets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/objectstore"
)

// fakeTrashMarks keeps the trash marks as docfields.Store does: one entry per record, named by a
// record id the fake hands out in order.
type fakeTrashMarks struct {
	mu      sync.Mutex
	marks   map[string]docfields.TrashedDocument
	cleared []string
}

func (f *fakeTrashMarks) MarkTrashed(_ context.Context, _, key, name string, now, purgeAfter time.Time) (docfields.TrashedDocument, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.marks == nil {
		f.marks = map[string]docfields.TrashedDocument{}
	}
	id := fmt.Sprintf("r%d", len(f.marks)+1)
	t := docfields.TrashedDocument{RecordID: id, FileName: name, OriginalKey: key, TrashKey: docfields.TrashPrefix + id + "/" + key, TrashedAt: now, PurgeAfter: purgeAfter}
	f.marks[id] = t
	return t, nil
}

func (f *fakeTrashMarks) ClearTrashed(_ context.Context, _, recordID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.marks, recordID)
	f.cleared = append(f.cleared, recordID)
	return nil
}

func (f *fakeTrashMarks) Trashed(_ context.Context, _, recordID string) (docfields.TrashedDocument, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.marks[recordID]
	if !ok {
		return docfields.TrashedDocument{}, docfields.ErrNotFound
	}
	return t, nil
}

func (f *fakeTrashMarks) ExpiredTrash(_ context.Context, _ string, now time.Time) ([]docfields.TrashedDocument, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docfields.TrashedDocument
	for _, t := range f.marks {
		if !t.PurgeAfter.After(now) {
			out = append(out, t)
		}
	}
	return out, nil
}

// purge drops a purged record's mark, as Fields.Remove drops the record that carries it.
func (f *fakeTrashMarks) purge(trashKey string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, t := range f.marks {
		if t.TrashKey == trashKey {
			delete(f.marks, id)
		}
	}
}

// trashFields is fakeFields whose Remove also drops the trash mark the record carried.
type trashFields struct {
	fakeFields
	marks *fakeTrashMarks
}

func (f *trashFields) Remove(ctx context.Context, identityID, key string) error {
	if err := f.fakeFields.Remove(ctx, identityID, key); err != nil {
		return err
	}
	f.marks.purge(key)
	return nil
}

var trashNow = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func trashFixture(t *testing.T, keys ...string) (*Browser, *trashFields, *fakeTrashMarks) {
	t.Helper()
	browser := opsFixture(t, keys...)
	marks := &fakeTrashMarks{}
	fields := &trashFields{marks: marks}
	browser.Fields, browser.Trash = fields, marks
	browser.TrashRetention = 30 * 24 * time.Hour
	browser.Now = func() time.Time { return trashNow }
	return browser, fields, marks
}

func TestTheFileManagerDeleteTrashesADocument(t *testing.T) {
	browser, fields, marks := trashFixture(t, "clienti/", "clienti/a.pdf", "clienti/b.aura-video.json")
	if err := browser.Delete(t.Context(), "owner-1", []string{"/clienti"}); err != nil {
		t.Fatal(err)
	}
	if got, want := allKeys(t, browser), []string{".aura-trash/r1/clienti/a.pdf"}; !slices.Equal(got, want) {
		t.Fatalf("keys = %v, want %v: the document waits in the trash, the folder marker and the Studio project go", got, want)
	}
	if want := "move owner-1 clienti/a.pdf -> .aura-trash/r1/clienti/a.pdf"; !slices.Contains(fields.calls, want) {
		t.Fatalf("field calls = %v, want the record carried with %q", fields.calls, want)
	}
	if _, err := marks.Trashed(t.Context(), "owner-1", "r1"); err != nil {
		t.Fatalf("the document is not marked trashed: %v", err)
	}
}

// A chat upload's key is its asset id; the trash names it by the filename the object carries.
func TestTheTrashNamesAChatUploadByItsFileName(t *testing.T) {
	browser, _, _ := trashFixture(t)
	placed := objectstore.PlaceAsset("asset-1", "Contratto ACME.pdf", objectstore.FolderChat)
	if _, err := browser.Objects.Put(t.Context(), objectstore.ObjectRef{Bucket: "aura-assets", Key: placed.Key},
		strings.NewReader("x"), objectstore.PutOptions{Size: 1, Metadata: placed.Metadata}); err != nil {
		t.Fatal(err)
	}
	if trashed := trashOf(t, browser, placed.Key); trashed.FileName != "Contratto ACME.pdf" {
		t.Fatalf("trashed as %q, want the upload's filename", trashed.FileName)
	}
}

func TestADeleteWithoutATrashIsFinal(t *testing.T) {
	browser := opsFixture(t, "chat/a.pdf")
	if err := browser.Delete(t.Context(), "owner-1", []string{"/chat/a.pdf"}); err != nil {
		t.Fatal(err)
	}
	if got := allKeys(t, browser); len(got) != 0 {
		t.Fatalf("keys = %v, want none", got)
	}
}

func TestPurgeAfterIsFixedAtTrashTime(t *testing.T) {
	browser, _, _ := trashFixture(t, "chat/a.pdf")
	trashed, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if !trashed.TrashedAt.Equal(trashNow) || !trashed.PurgeAfter.Equal(trashNow.Add(30*24*time.Hour)) {
		t.Fatalf("trashed %s, purge %s; want %s and 30 days later", trashed.TrashedAt, trashed.PurgeAfter, trashNow)
	}
	// A shorter retention set later does not move a purge already fixed.
	browser.TrashRetention = 24 * time.Hour
	sweep := TrashSweep{Browser: browser, Identities: identityList{"owner-1"}}
	if purged, err := sweep.SweepExpired(t.Context(), trashNow.Add(2*24*time.Hour)); err != nil || purged != 0 {
		t.Fatalf("sweep two days on = %d, %v; want nothing purged", purged, err)
	}
	if purged, err := sweep.SweepExpired(t.Context(), trashed.PurgeAfter); err != nil || purged != 1 {
		t.Fatalf("sweep at the purge time = %d, %v; want one purged", purged, err)
	}
	if got := allKeys(t, browser); len(got) != 0 {
		t.Fatalf("keys after the purge = %v, want none", got)
	}
}

func TestRestoreRefusesWhenTheOriginalKeyIsTaken(t *testing.T) {
	browser, _, marks := trashFixture(t, "chat/a.pdf")
	trashed, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	putKey(t, browser, "chat/a.pdf")
	if _, err := browser.Restore(t.Context(), "owner-1", trashed.RecordID); !errors.Is(err, ErrRestoreTaken) {
		t.Fatalf("restore over a new file = %v, want ErrRestoreTaken", err)
	}
	if got, want := allKeys(t, browser), []string{trashed.TrashKey, "chat/a.pdf"}; !slices.Equal(got, want) {
		t.Fatalf("keys = %v, want both files untouched %v", got, want)
	}
	if err := browser.Objects.Delete(t.Context(), objectstore.ObjectRef{Bucket: "aura-assets", Key: "chat/a.pdf"}); err != nil {
		t.Fatal(err)
	}
	if key, err := browser.Restore(t.Context(), "owner-1", trashed.RecordID); err != nil || key != "chat/a.pdf" {
		t.Fatalf("restore = %q, %v; want chat/a.pdf", key, err)
	}
	if got := allKeys(t, browser); !slices.Equal(got, []string{"chat/a.pdf"}) {
		t.Fatalf("keys after the restore = %v", got)
	}
	if !slices.Equal(marks.cleared, []string{trashed.RecordID}) {
		t.Fatalf("cleared marks = %v, want the restored record's", marks.cleared)
	}
}

// failingDeletes refuses the first n deletes, as a store that is briefly down would.
type failingDeletes struct {
	*objectstore.FakeStore
	n int
}

func (f *failingDeletes) Delete(ctx context.Context, ref objectstore.ObjectRef) error {
	if f.n > 0 {
		f.n--
		return errors.New("store unavailable")
	}
	return f.FakeStore.Delete(ctx, ref)
}

func TestTheSweepRetriesAFailedDelete(t *testing.T) {
	browser, fields, _ := trashFixture(t, "chat/a.pdf")
	if _, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf"); err != nil {
		t.Fatal(err)
	}
	browser.Objects = &failingDeletes{FakeStore: browser.Objects.(*objectstore.FakeStore), n: 1}
	sweep := TrashSweep{Browser: browser, Identities: identityList{"owner-1"}}
	later := trashNow.Add(31 * 24 * time.Hour)
	if purged, err := sweep.SweepExpired(t.Context(), later); err == nil || purged != 0 {
		t.Fatalf("first sweep = %d, %v; want the failed delete named", purged, err)
	}
	if slices.ContainsFunc(fields.calls, func(c string) bool { return strings.HasPrefix(c, "remove ") }) {
		t.Fatalf("the record went before its bytes: %v", fields.calls)
	}
	if purged, err := sweep.SweepExpired(t.Context(), later); err != nil || purged != 1 {
		t.Fatalf("second sweep = %d, %v; want the retry to purge it", purged, err)
	}
	if got := allKeys(t, browser); len(got) != 0 {
		t.Fatalf("keys = %v, want none", got)
	}
}

func TestTheTrashIsReservedToTheFileManager(t *testing.T) {
	browser, _, _ := trashFixture(t, "chat/a.pdf")
	trashed, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if err := browser.Delete(t.Context(), "owner-1", []string{"/" + trashed.TrashKey}); !errors.Is(err, ErrReservedPrefix) {
		t.Fatalf("delete inside the trash = %v, want ErrReservedPrefix", err)
	}
	if _, err := browser.Move(t.Context(), "owner-1", []string{"/" + trashed.TrashKey}, "/chat"); !errors.Is(err, ErrReservedPrefix) {
		t.Fatalf("move out of the trash = %v, want ErrReservedPrefix", err)
	}
}

func putKey(t *testing.T, browser *Browser, key string) {
	t.Helper()
	if _, err := browser.Objects.Put(t.Context(), objectstore.ObjectRef{Bucket: "aura-assets", Key: key},
		strings.NewReader("y"), objectstore.PutOptions{Size: 1}); err != nil {
		t.Fatal(err)
	}
}
