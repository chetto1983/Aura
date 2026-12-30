//go:build arcadedb_integration

package docfields

import (
	"context"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// unreadable marks a row as the ingest writes it for a file it cannot read, "" for one it can.
func unreadable(t *testing.T, c *arcadedb.Client, key, reason string) {
	t.Helper()
	if _, err := c.Command(context.Background(), "UPDATE IndexedDocument SET unreadable = :why WHERE source_key = :k",
		map[string]any{"why": reason, "k": key}); err != nil {
		t.Fatal(err)
	}
}

func TestAFileThatCannotBeReadIsListedAndNeitherFilledNorDrawn(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	arrives(t, s, ctx, id, c, "chat/chiusa.pdf", paperAt, "aaa1")
	arrives(t, s, ctx, id, c, "chat/buona.pdf", paperAt, "bbb2")
	unreadable(t, c, "chat/chiusa.pdf", "password")
	unreadable(t, c, "chat/buona.pdf", "")

	if got := dueKeys(t, s, ctx, id, both); !slices.Equal(got, []string{"chat/buona.pdf"}) {
		t.Fatalf("due to be filled: %v", got)
	}
	if got := drawAll(t, s, ctx, id); !slices.Equal(got, []string{"chat/buona.pdf"}) {
		t.Fatalf("drawn: %v", got)
	}
	all, err := s.List(ctx, id, ListQuery{FileType: "all", Sort: "file_name"})
	if err != nil || len(all.Rows) != 2 || all.Rows[0].Unreadable != "" || all.Rows[1].Unreadable != "password" {
		t.Fatalf("listed %+v, %v", all.Rows, err)
	}
	detail, err := s.Document(ctx, id, docID("chat/chiusa.pdf"))
	if err != nil || detail.Unreadable != "password" || detail.FileName != "chat/chiusa.pdf" || detail.SizeBytes != 1024 {
		t.Fatalf("opened %+v, %v", detail.DocumentRow, err)
	}

	// A new version at the same key is read as any other.
	arrives(t, s, ctx, id, c, "chat/chiusa.pdf", "2026-12-30 18:00:00.000", "ccc3")
	unreadable(t, c, "chat/chiusa.pdf", "")
	if got := dueKeys(t, s, ctx, id, both); !slices.Contains(got, "chat/chiusa.pdf") {
		t.Fatalf("the readable version is not due: %v", got)
	}
}

// A paper already filled and replaced by a locked one leaves "Da controllare".
func TestAFileThatCannotBeReadIsNotToCheck(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	arrives(t, s, ctx, id, c, "chat/a.pdf", paperAt, "aaa1")
	markFilled(t, c)
	waiting := func() int {
		list, err := s.List(ctx, id, ListQuery{Inbox: true, FileType: "all"})
		if err != nil {
			t.Fatal(err)
		}
		return list.Total
	}
	if waiting() != 1 {
		t.Fatal("the filled paper does not wait")
	}
	unreadable(t, c, "chat/a.pdf", "password")
	if got := waiting(); got != 0 {
		t.Fatalf("%d wait, want none", got)
	}
}

// One from before replaced by a locked one: the person's word would fill nothing, so the line that asks
// for it does not count it.
func TestAFileThatCannotBeReadIsNotAPaperFromBefore(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	oldPaper(t, c, "chat/a.pdf", "2026-10-01 10:00:00.000", "s1")
	oldPaper(t, c, "chat/b.pdf", "2026-10-01 10:00:00.000", "s2")
	if state := stateOf(t, s, ctx, id); state.Before != 2 {
		t.Fatalf("state = %+v", state)
	}
	unreadable(t, c, "chat/a.pdf", "password")
	if state := stateOf(t, s, ctx, id); state.Before != 1 {
		t.Fatalf("state = %+v, want the one that can be read", state)
	}
}

func TestARenameKeepsWhyAFileCannotBeRead(t *testing.T) {
	s, ctx, id, c := ingestedLibrary(t)
	ingest(t, c, id, oldKey, "scan0001.pdf", paperAt)
	unreadable(t, c, oldKey, "broken")
	runPass(t, s, ctx, id)
	rename(t, s, ctx, id, oldKey, newKey)
	all, err := s.List(ctx, id, ListQuery{FileType: "all"})
	if err != nil || len(all.Rows) != 1 || all.Rows[0].SourceKey != newKey || all.Rows[0].Unreadable != "broken" {
		t.Fatalf("after the rename %+v, %v", all.Rows, err)
	}
}
