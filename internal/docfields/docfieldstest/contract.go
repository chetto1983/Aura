// Package docfieldstest holds an in-memory stand-in for the document fields store and the
// contract that binds it to the real one. Tests in other packages use Memory; the contract runs
// on Memory in this package's unit test and on docfields.Store against a live ArcadeDB, so the
// stand-in cannot drift from what production does.
package docfieldstest

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/docfields"
)

// TrashStore is what the file manager's trash asks of the document fields store: the records
// that travel with a file, and the trash marks they carry.
type TrashStore interface {
	Move(ctx context.Context, identityID, fromKey, toKey string) error
	CopyRecord(ctx context.Context, identityID, fromKey, toKey string) error
	Remove(ctx context.Context, identityID, key string) error
	MarkTrashed(ctx context.Context, identityID, key, name string, now, purgeAfter time.Time) (docfields.TrashedDocument, error)
	ClearTrashed(ctx context.Context, identityID, recordID string) error
	Trashed(ctx context.Context, identityID, recordID string) (docfields.TrashedDocument, error)
	TrashList(ctx context.Context, identityID string) ([]docfields.TrashedDocument, error)
	ExpiredTrash(ctx context.Context, identityID string, now time.Time) ([]docfields.TrashedDocument, error)
}

// Opener gives each case a store and an identity no other case has written to.
type Opener func(t *testing.T) (TrashStore, string)

var contractNow = time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

const contractRetention = 30 * 24 * time.Hour

// RunTrashContract runs the behaviours the file manager's trash relies on against the store
// open gives.
func RunTrashContract(t *testing.T, open Opener) {
	t.Helper()
	cases := map[string]func(*testing.T, *contract){
		"a mark makes the key's record and names it":           markNamesTheRecord,
		"a record is trashed only under its trash key":         trashedOnlyUnderTheTrashKey,
		"a move carries the record and drops the target's":     moveReplacesTheTarget,
		"a copy gets a record of its own":                      copyGetsItsOwnRecord,
		"remove drops the record":                              removeDropsTheRecord,
		"the trash lists newest first and expires what is due": trashListsNewestFirst,
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			store, identityID := open(t)
			run(t, &contract{t: t, store: store, identityID: identityID, ctx: context.Background()})
		})
	}
}

type contract struct {
	t          *testing.T
	store      TrashStore
	identityID string
	ctx        context.Context
}

func (c *contract) mark(key, name string, at time.Time) docfields.TrashedDocument {
	c.t.Helper()
	t, err := c.store.MarkTrashed(c.ctx, c.identityID, key, name, at, at.Add(contractRetention))
	if err != nil {
		c.t.Fatalf("mark %s: %v", key, err)
	}
	return t
}

// recordOf is the id of key's record, read the only way the trash can: by marking it, then
// taking the mark back.
func (c *contract) recordOf(key string) string {
	c.t.Helper()
	id := c.mark(key, "", contractNow).RecordID
	c.must(c.store.ClearTrashed(c.ctx, c.identityID, id))
	return id
}

func (c *contract) must(err error) {
	c.t.Helper()
	if err != nil {
		c.t.Fatal(err)
	}
}

func (c *contract) trashed(recordID string) (docfields.TrashedDocument, bool) {
	c.t.Helper()
	got, err := c.store.Trashed(c.ctx, c.identityID, recordID)
	if errors.Is(err, docfields.ErrNotFound) {
		return docfields.TrashedDocument{}, false
	}
	c.must(err)
	return got, true
}

func (c *contract) listed() []string {
	c.t.Helper()
	list, err := c.store.TrashList(c.ctx, c.identityID)
	c.must(err)
	return recordIDs(list)
}

func recordIDs(list []docfields.TrashedDocument) []string {
	out := make([]string, 0, len(list))
	for _, t := range list {
		out = append(out, t.RecordID)
	}
	return out
}

func markNamesTheRecord(t *testing.T, c *contract) {
	first := c.mark("chat/a.pdf", "", contractNow)
	if first.RecordID == "" || first.FileName != "a.pdf" || first.OriginalKey != "chat/a.pdf" ||
		first.TrashKey != docfields.TrashPrefix+first.RecordID+"/chat/a.pdf" ||
		!first.TrashedAt.Equal(contractNow) || !first.PurgeAfter.Equal(contractNow.Add(contractRetention)) {
		t.Fatalf("first mark = %+v; an empty name falls back to the key's last part", first)
	}
	again := c.mark("chat/a.pdf", "Contratto ACME.pdf", contractNow)
	if again.RecordID != first.RecordID || again.FileName != "Contratto ACME.pdf" {
		t.Fatalf("second mark = %+v, want the same record %s renamed", again, first.RecordID)
	}
}

func trashedOnlyUnderTheTrashKey(t *testing.T, c *contract) {
	entry := c.mark("chat/a.pdf", "A.pdf", contractNow)
	if _, ok := c.trashed(entry.RecordID); ok || len(c.listed()) != 0 {
		t.Fatal("a record still on its key is in the trash")
	}
	c.must(c.store.Move(c.ctx, c.identityID, "chat/a.pdf", entry.TrashKey))
	got, ok := c.trashed(entry.RecordID)
	if !ok || got.TrashKey != entry.TrashKey || got.OriginalKey != "chat/a.pdf" || got.FileName != "A.pdf" ||
		!got.TrashedAt.Equal(contractNow) || !got.PurgeAfter.Equal(contractNow.Add(contractRetention)) {
		t.Fatalf("trashed = %+v, %v; want the entry the mark returned", got, ok)
	}
	c.must(c.store.Move(c.ctx, c.identityID, entry.TrashKey, "chat/a.pdf"))
	if _, ok := c.trashed(entry.RecordID); ok {
		t.Fatal("a record moved back is still in the trash")
	}
	c.must(c.store.ClearTrashed(c.ctx, c.identityID, entry.RecordID))
	if back := c.recordOf("chat/a.pdf"); back != entry.RecordID {
		t.Fatalf("the restored key's record is %s, want %s back", back, entry.RecordID)
	}
}

func moveReplacesTheTarget(t *testing.T, c *contract) {
	a, b := c.recordOf("chat/a.pdf"), c.recordOf("chat/b.pdf")
	c.must(c.store.Move(c.ctx, c.identityID, "chat/a.pdf", "chat/a.pdf"))
	if got := c.recordOf("chat/a.pdf"); got != a {
		t.Fatalf("a move onto itself changed the record to %s", got)
	}
	c.must(c.store.Move(c.ctx, c.identityID, "chat/a.pdf", "chat/b.pdf"))
	if got := c.recordOf("chat/b.pdf"); got != a {
		t.Fatalf("the target's record is %s, want the moved %s", got, a)
	}
	if got := c.recordOf("chat/a.pdf"); got == a || got == b {
		t.Fatalf("the moved-from key kept record %s", got)
	}
}

func copyGetsItsOwnRecord(t *testing.T, c *contract) {
	a := c.recordOf("chat/a.pdf")
	c.must(c.store.CopyRecord(c.ctx, c.identityID, "chat/a.pdf", "chat/copia.pdf"))
	if got := c.recordOf("chat/copia.pdf"); got == a {
		t.Fatal("the copy shares the source's record")
	}
	if got := c.recordOf("chat/a.pdf"); got != a {
		t.Fatalf("the source's record is %s, want %s", got, a)
	}
}

func removeDropsTheRecord(t *testing.T, c *contract) {
	entry := c.mark("chat/a.pdf", "", contractNow)
	c.must(c.store.Move(c.ctx, c.identityID, "chat/a.pdf", entry.TrashKey))
	c.must(c.store.Remove(c.ctx, c.identityID, entry.TrashKey))
	if _, ok := c.trashed(entry.RecordID); ok || len(c.listed()) != 0 {
		t.Fatal("a removed record is still in the trash")
	}
	c.must(c.store.Remove(c.ctx, c.identityID, "chat/nothing.pdf"))
}

func trashListsNewestFirst(t *testing.T, c *contract) {
	var ids []string
	for i, key := range []string{"chat/1.pdf", "chat/2.pdf", "chat/3.pdf"} {
		entry := c.mark(key, "", contractNow.Add(time.Duration(i)*time.Hour))
		c.must(c.store.Move(c.ctx, c.identityID, key, entry.TrashKey))
		ids = append(ids, entry.RecordID)
	}
	if got, want := c.listed(), []string{ids[2], ids[1], ids[0]}; !slices.Equal(got, want) {
		t.Fatalf("trash = %v, want %v", got, want)
	}
	for _, step := range []struct {
		at   time.Time
		want []string
	}{
		{contractNow.Add(contractRetention - time.Second), []string{}},
		{contractNow.Add(contractRetention + time.Hour), []string{ids[1], ids[0]}},
	} {
		expired, err := c.store.ExpiredTrash(c.ctx, c.identityID, step.at)
		c.must(err)
		if got := recordIDs(expired); !slices.Equal(got, step.want) {
			t.Fatalf("expired at %s = %v, want %v", step.at, got, step.want)
		}
	}
}
