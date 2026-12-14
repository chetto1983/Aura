//go:build arcadedb_integration

package docfields

import (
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
		keys := []string{}
		for _, row := range got.Rows {
			keys = append(keys, row.SourceKey)
		}
		return keys
	}
	if got := list(); len(got) != 3 {
		t.Fatalf("first search: %v", got)
	}

	// a no longer holds the phrase, and c is deleted.
	if _, err := c.Command(ctx, "UPDATE Passage SET text = 'nothing to find' WHERE source_key = 'chat/a.txt'", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Command(ctx, "DELETE FROM IndexedDocument WHERE source_key = 'chat/c.txt'", nil); err != nil {
		t.Fatal(err)
	}
	at = memoryStart.Add(5*time.Minute - time.Second)
	if got := list(); len(got) != 2 || got[0] != "chat/a.txt" || got[1] != "chat/b.txt" {
		t.Fatalf("within five minutes: %v, want a and b", got)
	}
	near, err := s.Neighbors(ctx, id, docID("chat/a.txt"), q)
	if err != nil || near.Position == nil || *near.Position != 0 || near.Next != docID("chat/b.txt") {
		t.Fatalf("neighbours within five minutes: %+v %v", near, err)
	}
	ids, err := s.Select(ctx, id, q, nil)
	if err != nil || len(ids) != 2 {
		t.Fatalf("select within five minutes: %v %v", ids, err)
	}

	at = memoryStart.Add(5*time.Minute + time.Second)
	if got := list(); len(got) != 1 || got[0] != "chat/b.txt" {
		t.Fatalf("after five minutes: %v, want b alone", got)
	}
}
