package assets

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/objectstore"
)

var errStoreDown = errors.New("store down")

// faultyStore fails the Head of one key, or every Copy, as a store that is briefly down would.
type faultyStore struct {
	*objectstore.FakeStore
	headKey string
	copyErr error
}

func (s *faultyStore) Head(ctx context.Context, ref objectstore.ObjectRef) (objectstore.Attrs, error) {
	if ref.Key == s.headKey {
		return objectstore.Attrs{}, errStoreDown
	}
	return s.FakeStore.Head(ctx, ref)
}

func (s *faultyStore) Copy(ctx context.Context, src, dst objectstore.ObjectRef, opts objectstore.CopyOptions) error {
	if s.copyErr != nil {
		return s.copyErr
	}
	return s.FakeStore.Copy(ctx, src, dst, opts)
}

func faulty(browser *Browser) *faultyStore {
	store := &faultyStore{FakeStore: browser.Objects.(*objectstore.FakeStore)}
	browser.Objects = store
	return store
}

// faultyMarks fails a mark, a clear or one identity's expiry list, and lists the expired entries
// it is given, in that order, as a list read before a restore would.
type faultyMarks struct {
	*fakeTrashMarks
	markErr, clearErr error
	expiryFails       string
	listed            []docfields.TrashedDocument
}

func (f faultyMarks) MarkTrashed(ctx context.Context, identityID, key, name string, now, purgeAfter time.Time) (docfields.TrashedDocument, error) {
	if f.markErr != nil {
		return docfields.TrashedDocument{}, f.markErr
	}
	return f.fakeTrashMarks.MarkTrashed(ctx, identityID, key, name, now, purgeAfter)
}

func (f faultyMarks) ClearTrashed(ctx context.Context, identityID, recordID string) error {
	if f.clearErr != nil {
		return f.clearErr
	}
	return f.fakeTrashMarks.ClearTrashed(ctx, identityID, recordID)
}

func (f faultyMarks) ExpiredTrash(ctx context.Context, identityID string, now time.Time) ([]docfields.TrashedDocument, error) {
	if identityID == f.expiryFails {
		return nil, errStoreDown
	}
	if f.listed != nil {
		return f.listed, nil
	}
	return f.fakeTrashMarks.ExpiredTrash(ctx, identityID, now)
}

func trashOf(t *testing.T, browser *Browser, key string) docfields.TrashedDocument {
	t.Helper()
	trashed, err := browser.TrashKey(t.Context(), "owner-1", key)
	if err != nil {
		t.Fatal(err)
	}
	return trashed
}

func TestTheTrashRetentionDefaultsToThirtyDays(t *testing.T) {
	for _, c := range []struct{ set, want time.Duration }{
		{0, 30 * 24 * time.Hour},
		{-time.Hour, 30 * 24 * time.Hour},
		{time.Nanosecond, time.Nanosecond},
	} {
		browser, _, _ := trashFixture(t, "chat/a.pdf")
		browser.TrashRetention = c.set
		if trashed := trashOf(t, browser, "chat/a.pdf"); !trashed.PurgeAfter.Equal(trashNow.Add(c.want)) {
			t.Errorf("retention %s: purge %s, want %s", c.set, trashed.PurgeAfter, trashNow.Add(c.want))
		}
	}
}

func TestEveryTrashOperationNeedsTheMarks(t *testing.T) {
	browser := opsFixture(t, "chat/a.pdf")
	if _, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf"); err == nil {
		t.Error("trash without marks succeeded")
	}
	if _, err := browser.Restore(t.Context(), "owner-1", "r1"); err == nil {
		t.Error("restore without marks succeeded")
	}
	if err := browser.Purge(t.Context(), "owner-1", "r1"); err == nil {
		t.Error("purge without marks succeeded")
	}
	if got := allKeys(t, browser); !slices.Equal(got, []string{"chat/a.pdf"}) {
		t.Fatalf("keys = %v, want the document untouched", got)
	}
}

// A trash that cannot reach the bucket, check the key or write the mark moves nothing.
func TestATrashThatFailsBeforeTheMoveLeavesTheDocument(t *testing.T) {
	for _, c := range []struct {
		name, identity string
		inject         func(*Browser, *fakeTrashMarks)
	}{
		{"no identity", "", func(*Browser, *fakeTrashMarks) {}},
		{"the head fails", "owner-1", func(b *Browser, _ *fakeTrashMarks) { faulty(b).headKey = "chat/a.pdf" }},
		{"the mark fails", "owner-1", func(b *Browser, m *fakeTrashMarks) { b.Trash = faultyMarks{fakeTrashMarks: m, markErr: errStoreDown} }},
	} {
		browser, _, marks := trashFixture(t, "chat/a.pdf")
		c.inject(browser, marks)
		if _, err := browser.TrashKey(t.Context(), c.identity, "chat/a.pdf"); err == nil {
			t.Errorf("%s: the trash succeeded", c.name)
		}
		if got := allKeys(t, browser); !slices.Equal(got, []string{"chat/a.pdf"}) || len(marks.marks) != 0 {
			t.Errorf("%s: keys %v, marks %v; want the document untouched and unmarked", c.name, got, marks.marks)
		}
	}
}

// A trash move that fails takes its mark back; when that fails too, the stray mark is logged.
func TestAFailedTrashMoveTakesItsMarkBack(t *testing.T) {
	browser, _, marks := trashFixture(t, "chat/a.pdf")
	faulty(browser).copyErr = errStoreDown
	if _, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf"); !errors.Is(err, errStoreDown) {
		t.Fatalf("trash = %v, want the failed copy", err)
	}
	if len(marks.marks) != 0 {
		t.Fatalf("marks = %v, want the failed move's taken back", marks.marks)
	}
	browser.Trash = faultyMarks{fakeTrashMarks: marks, clearErr: errStoreDown}
	logs := captureWarnings(t)
	if _, err := browser.TrashKey(t.Context(), "owner-1", "chat/a.pdf"); !errors.Is(err, errStoreDown) {
		t.Fatalf("trash = %v, want the failed copy", err)
	}
	if !strings.Contains(logs.String(), "a failed trash move left its mark") {
		t.Fatalf("the stray mark was not logged: %q", logs.String())
	}
}

// A restore that cannot reach the bucket, check either key or copy the document back leaves it
// in the trash, still marked.
func TestARestoreThatFailsLeavesTheDocumentInTheTrash(t *testing.T) {
	for _, c := range []struct {
		name, identity string
		inject         func(*Browser, docfields.TrashedDocument)
	}{
		{"no identity", "", func(*Browser, docfields.TrashedDocument) {}},
		{"the original key's head fails", "owner-1", func(b *Browser, d docfields.TrashedDocument) { faulty(b).headKey = d.OriginalKey }},
		{"the trashed copy's head fails", "owner-1", func(b *Browser, d docfields.TrashedDocument) { faulty(b).headKey = d.TrashKey }},
		{"the copy back fails", "owner-1", func(b *Browser, _ docfields.TrashedDocument) { faulty(b).copyErr = errStoreDown }},
	} {
		browser, _, marks := trashFixture(t, "chat/a.pdf")
		trashed := trashOf(t, browser, "chat/a.pdf")
		c.inject(browser, trashed)
		if _, err := browser.Restore(t.Context(), c.identity, trashed.RecordID); err == nil {
			t.Errorf("%s: the restore succeeded", c.name)
		}
		if got := allKeys(t, browser); !slices.Equal(got, []string{trashed.TrashKey}) || len(marks.cleared) != 0 {
			t.Errorf("%s: keys %v, cleared %v; want the document in the trash, still marked", c.name, got, marks.cleared)
		}
	}
}

func TestRestoringAnUnknownEntryTouchesNothing(t *testing.T) {
	browser, fields, _ := trashFixture(t, "chat/a.pdf")
	if _, err := browser.Restore(t.Context(), "owner-1", "r9"); !errors.Is(err, docfields.ErrNotFound) {
		t.Fatalf("restore = %v, want ErrNotFound", err)
	}
	if len(fields.calls) != 0 {
		t.Fatalf("field calls = %v, want none", fields.calls)
	}
}

// Finishing a half-done purge can fail at the record too: the entry stays, and the restore says
// why rather than that the document is gone.
func TestAHalfPurgeThatCannotDropItsRecordSaysSo(t *testing.T) {
	browser, fields, marks := trashFixture(t, "chat/a.pdf")
	trashed := trashOf(t, browser, "chat/a.pdf")
	if err := browser.Objects.Delete(t.Context(), objectstore.ObjectRef{Bucket: "aura-assets", Key: trashed.TrashKey}); err != nil {
		t.Fatal(err)
	}
	fields.err = errStoreDown
	if _, err := browser.Restore(t.Context(), "owner-1", trashed.RecordID); !errors.Is(err, errStoreDown) {
		t.Fatalf("restore = %v, want the record's removal failure", err)
	}
	if _, err := marks.Trashed(t.Context(), "owner-1", trashed.RecordID); err != nil {
		t.Fatalf("the entry went although its record stayed: %v", err)
	}
}

// A purge that cannot reach the bucket or look up the asset row keeps the trashed bytes.
func TestAPurgeThatFailsKeepsTheTrashedBytes(t *testing.T) {
	for _, c := range []struct {
		name, identity string
		inject         func(*Browser)
	}{
		{"no identity", "", func(*Browser) {}},
		{"the row lookup fails", "owner-1", func(b *Browser) {
			b.Rows = rowsFailing{fakeAssetStore: newFakeAssetStore(), lookup: errStoreDown}
		}},
	} {
		browser, _, marks := trashFixture(t, "chat/a.pdf")
		trashed := trashOf(t, browser, "chat/a.pdf")
		c.inject(browser)
		if err := browser.Purge(t.Context(), c.identity, trashed.RecordID); err == nil {
			t.Errorf("%s: the purge succeeded", c.name)
		}
		if got := allKeys(t, browser); !slices.Equal(got, []string{trashed.TrashKey}) || len(marks.marks) != 1 {
			t.Errorf("%s: keys %v, marks %v; want the trashed document kept", c.name, got, marks.marks)
		}
	}
}

// A purge retires the asset row that followed the document into the trash; a row it cannot
// finalize stays deleting for the retention sweep, and the miss is logged.
func TestAPurgeRetiresTheDocumentsAssetRow(t *testing.T) {
	browser, _, _ := trashFixture(t, "chat/a.pdf", "chat/b.pdf")
	rows := withAssetRow(browser,
		Asset{ID: "asset-a", IdentityID: "owner-1", Status: StatusAccepted, ObjectBucket: "aura-assets", ObjectKey: "chat/a.pdf"},
		Asset{ID: "asset-b", IdentityID: "owner-1", Status: StatusAccepted, ObjectBucket: "aura-assets", ObjectKey: "chat/b.pdf"})
	a, b := trashOf(t, browser, "chat/a.pdf"), trashOf(t, browser, "chat/b.pdf")
	if err := browser.Purge(t.Context(), "owner-1", a.RecordID); err != nil {
		t.Fatal(err)
	}
	if row, ok := rows.row("asset-a"); ok {
		t.Fatalf("the row outlived its purged document: %+v", row)
	}
	browser.Rows = rowsFailing{fakeAssetStore: rows, finalize: errStoreDown}
	logs := captureWarnings(t)
	if err := browser.Purge(t.Context(), "owner-1", b.RecordID); err != nil {
		t.Fatalf("purge = %v; the bytes are gone, so the purge is done", err)
	}
	if !strings.Contains(logs.String(), "a purge left the row for the retention sweep") {
		t.Fatalf("the unfinalized row was not logged: %q", logs.String())
	}
}

func TestAPurgeWithoutDocumentFieldsRemovesTheBytes(t *testing.T) {
	browser, _, _ := trashFixture(t, "chat/a.pdf")
	trashed := trashOf(t, browser, "chat/a.pdf")
	browser.Fields = nil
	if err := browser.Purge(t.Context(), "owner-1", trashed.RecordID); err != nil {
		t.Fatal(err)
	}
	if got := allKeys(t, browser); len(got) != 0 {
		t.Fatalf("keys = %v, want none", got)
	}
}

func TestTheSweepReportsIdentitiesItCannotList(t *testing.T) {
	browser, _, _ := trashFixture(t)
	sweep := TrashSweep{Browser: browser, Identities: failingIdentities{err: errStoreDown}}
	if purged, err := sweep.SweepExpired(t.Context(), trashNow); purged != 0 || !errors.Is(err, errStoreDown) {
		t.Fatalf("sweep = %d, %v; want nothing purged and the failure named", purged, err)
	}
}

// One failure does not stop the sweep: an identity whose trash cannot be read, an entry restored
// since the list, and an entry whose bytes will not go are each passed over, and what follows
// them is purged.
func TestTheSweepPassesOverWhatItCannotPurge(t *testing.T) {
	browser, _, marks := trashFixture(t, "chat/a.pdf", "chat/b.pdf", "chat/c.pdf")
	a, b, c := trashOf(t, browser, "chat/a.pdf"), trashOf(t, browser, "chat/b.pdf"), trashOf(t, browser, "chat/c.pdf")
	if _, err := browser.Restore(t.Context(), "owner-1", a.RecordID); err != nil {
		t.Fatal(err)
	}
	browser.Trash = faultyMarks{fakeTrashMarks: marks, expiryFails: "owner-0", listed: []docfields.TrashedDocument{a, b, c}}
	browser.Objects = &failingDeletes{FakeStore: browser.Objects.(*objectstore.FakeStore), n: 1}
	sweep := TrashSweep{Browser: browser, Identities: identityList{"owner-0", "owner-1"}}
	purged, err := sweep.SweepExpired(t.Context(), trashNow.Add(31*24*time.Hour))
	if purged != 1 || err == nil || !strings.Contains(err.Error(), "owner-0") || !strings.Contains(err.Error(), b.RecordID) {
		t.Fatalf("sweep = %d, %v; want c purged, owner-0 and %s named", purged, err, b.RecordID)
	}
	if got, want := allKeys(t, browser), []string{b.TrashKey, "chat/a.pdf"}; !slices.Equal(got, want) {
		t.Fatalf("keys = %v, want %v", got, want)
	}
}
