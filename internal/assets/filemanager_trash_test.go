package assets

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/docfields/docfieldstest"
	"github.com/chetto1983/aura/internal/objectstore"
)

// trashStore is the store the trash contract binds to docfields.Store
// (docfieldstest.RunTrashContract), with the calls it took recorded and failures injected:
// marks, clears and field writes that fail, an identity whose expiry list cannot be read, and an
// expiry list read before a restore.
type trashStore struct {
	*docfieldstest.Memory
	mu                           sync.Mutex
	calls                        []string
	fieldsErr, markErr, clearErr error
	expiryFails                  string
	listed                       []docfields.TrashedDocument
	// library is the content hashes owner-1's index holds; nil is an identity never indexed.
	library    []string
	libraryErr error
}

func (s *trashStore) LibraryHashes(_ context.Context, identityID string) ([]string, bool, error) {
	if identityID != "owner-1" {
		return nil, false, nil
	}
	return s.library, s.library != nil, s.libraryErr
}

// took records a call the store took; a call that failed changed nothing, and is not recorded.
func (s *trashStore) took(call string, err error) error {
	if err == nil {
		s.mu.Lock()
		s.calls = append(s.calls, call)
		s.mu.Unlock()
	}
	return err
}

func (s *trashStore) Move(ctx context.Context, identityID, fromKey, toKey string) error {
	if s.fieldsErr != nil {
		return s.fieldsErr
	}
	return s.took("move "+identityID+" "+fromKey+" -> "+toKey, s.Memory.Move(ctx, identityID, fromKey, toKey))
}

func (s *trashStore) CopyRecord(ctx context.Context, identityID, fromKey, toKey string) error {
	if s.fieldsErr != nil {
		return s.fieldsErr
	}
	return s.took("copy "+identityID+" "+fromKey+" -> "+toKey, s.Memory.CopyRecord(ctx, identityID, fromKey, toKey))
}

func (s *trashStore) Remove(ctx context.Context, identityID, key string) error {
	if s.fieldsErr != nil {
		return s.fieldsErr
	}
	return s.took("remove "+identityID+" "+key, s.Memory.Remove(ctx, identityID, key))
}

func (s *trashStore) MarkTrashed(ctx context.Context, identityID, key, name string, now, purgeAfter time.Time) (docfields.TrashedDocument, error) {
	if s.markErr != nil {
		return docfields.TrashedDocument{}, s.markErr
	}
	t, err := s.Memory.MarkTrashed(ctx, identityID, key, name, now, purgeAfter)
	return t, s.took("mark "+identityID+" "+t.RecordID, err)
}

func (s *trashStore) ClearTrashed(ctx context.Context, identityID, recordID string) error {
	if s.clearErr != nil {
		return s.clearErr
	}
	return s.took("clear "+identityID+" "+recordID, s.Memory.ClearTrashed(ctx, identityID, recordID))
}

func (s *trashStore) ExpiredTrash(ctx context.Context, identityID string, now time.Time) ([]docfields.TrashedDocument, error) {
	if identityID == s.expiryFails {
		return nil, errStoreDown
	}
	if s.listed != nil {
		return s.listed, nil
	}
	return s.Memory.ExpiredTrash(ctx, identityID, now)
}

// recorded is every call the store took, in order.
func (s *trashStore) recorded() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.calls)
}

// ids are the record ids of the calls of one kind (mark or clear) owner-1 made.
func (s *trashStore) ids(kind string) []string {
	var out []string
	for _, call := range s.recorded() {
		if id, ok := strings.CutPrefix(call, kind+" owner-1 "); ok {
			out = append(out, id)
		}
	}
	return out
}

// strayMarks are the marks owner-1 made and never took back.
func (s *trashStore) strayMarks() []string {
	cleared := s.ids("clear")
	return slices.DeleteFunc(s.ids("mark"), func(id string) bool { return slices.Contains(cleared, id) })
}

func (s *trashStore) trash(t *testing.T) []docfields.TrashedDocument {
	t.Helper()
	list, err := s.TrashList(t.Context(), "owner-1")
	if err != nil {
		t.Fatal(err)
	}
	return list
}

var trashNow = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

func trashFixture(t *testing.T, keys ...string) (*Browser, *trashStore) {
	t.Helper()
	browser := opsFixture(t, keys...)
	store := &trashStore{Memory: docfieldstest.NewMemory()}
	browser.Fields, browser.Trash = store, store
	browser.TrashRetention = 30 * 24 * time.Hour
	browser.Now = func() time.Time { return trashNow }
	return browser, store
}

func TestTheFileManagerDeleteTrashesADocument(t *testing.T) {
	browser, store := trashFixture(t, "clienti/", "clienti/a.pdf", "clienti/b.aura-video.json")
	if err := browser.Delete(t.Context(), "owner-1", []string{"/clienti"}); err != nil {
		t.Fatal(err)
	}
	if got, want := allKeys(t, browser), []string{".aura-trash/r1/clienti/a.pdf"}; !slices.Equal(got, want) {
		t.Fatalf("keys = %v, want %v: the document waits in the trash, the folder marker and the Studio project go", got, want)
	}
	if want := "move owner-1 clienti/a.pdf -> .aura-trash/r1/clienti/a.pdf"; !slices.Contains(store.recorded(), want) {
		t.Fatalf("field calls = %v, want the record carried with %q", store.recorded(), want)
	}
	if _, err := store.Trashed(t.Context(), "owner-1", "r1"); err != nil {
		t.Fatalf("the document is not marked trashed: %v", err)
	}
}

// A chat upload's key is its asset id; the trash names it by the filename the object carries.
func TestTheTrashNamesAChatUploadByItsFileName(t *testing.T) {
	browser, _ := trashFixture(t)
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
	browser, _ := trashFixture(t, "chat/a.pdf")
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
	browser, store := trashFixture(t, "chat/a.pdf")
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
	if cleared := store.ids("clear"); !slices.Equal(cleared, []string{trashed.RecordID}) {
		t.Fatalf("cleared marks = %v, want the restored record's", cleared)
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
	browser, store := trashFixture(t, "chat/a.pdf")
	if _, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf"); err != nil {
		t.Fatal(err)
	}
	browser.Objects = &failingDeletes{FakeStore: browser.Objects.(*objectstore.FakeStore), n: 1}
	sweep := TrashSweep{Browser: browser, Identities: identityList{"owner-1"}}
	later := trashNow.Add(31 * 24 * time.Hour)
	if purged, err := sweep.SweepExpired(t.Context(), later); err == nil || purged != 0 {
		t.Fatalf("first sweep = %d, %v; want the failed delete named", purged, err)
	}
	if slices.ContainsFunc(store.recorded(), func(c string) bool { return strings.HasPrefix(c, "remove ") }) {
		t.Fatalf("the record went before its bytes: %v", store.recorded())
	}
	if purged, err := sweep.SweepExpired(t.Context(), later); err != nil || purged != 1 {
		t.Fatalf("second sweep = %d, %v; want the retry to purge it", purged, err)
	}
	if got := allKeys(t, browser); len(got) != 0 {
		t.Fatalf("keys = %v, want none", got)
	}
}

func TestTheTrashIsReservedToTheFileManager(t *testing.T) {
	browser, _ := trashFixture(t, "chat/a.pdf")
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
