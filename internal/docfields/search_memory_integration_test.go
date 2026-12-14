//go:build arcadedb_integration

package docfields

import (
	"slices"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
)

func TestContentSearchIsRememberedForFiveMinutes(t *testing.T) {
	s, ctx, id, c := contentLibrary(t)
	at := memoryStart
	s.now = func() time.Time { return at }
	for i, key := range []string{"chat/a.txt", "chat/b.txt", "chat/c.txt"} {
		indexDocument(t, c, key, "2026-12-14 10:0"+string(rune('0'+i))+":00.000", "the relief valve opens")
	}
	q := ListQuery{Search: "relief valve", SearchMode: "content", Sort: "file_name", Fields: arcadedb.FieldFilter{IncludeUnreviewed: true}}
	list := func() []string {
		t.Helper()
		got, err := s.List(ctx, id, q)
		if err != nil {
			t.Fatal(err)
		}
		return keysOf(got.Rows)
	}
	if got := list(); len(got) != 3 {
		t.Fatalf("first search: %v", got)
	}

	// a no longer holds the phrase and b's record is gone, both by hand: the library's version (its
	// passages and its latest indexed_at) stays the same, so the memory serves its reading until it
	// expires, and the rows still come from the records that exist.
	if _, err := c.Command(ctx, "UPDATE Passage SET text = 'nothing to find' WHERE source_key = 'chat/a.txt'", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Command(ctx, "DELETE FROM IndexedDocument WHERE source_key = 'chat/b.txt'", nil); err != nil {
		t.Fatal(err)
	}
	at = memoryStart.Add(5*time.Minute - time.Second)
	if got := list(); !slices.Equal(got, []string{"chat/a.txt", "chat/c.txt"}) {
		t.Fatalf("within five minutes: %v, want a and c", got)
	}
	near, err := s.Neighbors(ctx, id, docID("chat/a.txt"), q)
	if err != nil || near.Position == nil || *near.Position != 0 || near.Next != docID("chat/c.txt") {
		t.Fatalf("neighbours within five minutes: %+v %v", near, err)
	}
	ids, err := s.Select(ctx, id, q, nil)
	if err != nil || len(ids) != 2 {
		t.Fatalf("select within five minutes: %v %v", ids, err)
	}

	at = memoryStart.Add(5*time.Minute + time.Second)
	if got := list(); !slices.Equal(got, []string{"chat/c.txt"}) {
		t.Fatalf("after five minutes: %v, want c alone", got)
	}
}

// TestContentSearchSeesTheIngestAtOnce is the upload the live snippet E2E makes: a document indexed
// while a search is remembered is found by the next request, and one re-indexed without the phrase
// leaves it, because the ingest changes the library's version.
func TestContentSearchSeesTheIngestAtOnce(t *testing.T) {
	s, ctx, id, c := contentLibrary(t)
	s.now = func() time.Time { return memoryStart }
	indexDocument(t, c, "chat/a.txt", "2026-12-14 10:00:00.000", "the relief valve opens")
	q := ListQuery{Search: "relief valve", SearchMode: "content", Sort: "file_name", Fields: arcadedb.FieldFilter{IncludeUnreviewed: true}}
	list := func() []string {
		t.Helper()
		got, err := s.List(ctx, id, q)
		if err != nil {
			t.Fatal(err)
		}
		return keysOf(got.Rows)
	}
	if got := list(); !slices.Equal(got, []string{"chat/a.txt"}) {
		t.Fatalf("first search: %v", got)
	}
	indexDocument(t, c, "chat/b.txt", "2026-12-14 10:05:00.000", "the relief valve closes")
	if got := list(); !slices.Equal(got, []string{"chat/a.txt", "chat/b.txt"}) {
		t.Fatalf("after b was indexed: %v, want a and b", got)
	}
	indexDocument(t, c, "chat/a.txt", "2026-12-14 10:06:00.000", "nothing to find")
	if got := list(); !slices.Equal(got, []string{"chat/b.txt"}) {
		t.Fatalf("after a was indexed again: %v, want b alone", got)
	}
}
