//go:build arcadedb_integration

package docfields

import (
	"context"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// hashLibrary indexes three documents: the same bytes under two names, and one other.
func hashLibrary(t *testing.T) (*Store, context.Context, string, *arcadedb.Client) {
	t.Helper()
	s, ctx, id, c := indexedLibrary(t)
	indexDocument(t, c, "chat/fattura.xlsx", "2026-12-04 10:00:00.000", "Fattura 3")
	indexDocument(t, c, "uploads/fattura copia.xlsx", "2026-12-04 11:00:00.000", "Fattura 3")
	indexDocument(t, c, "chat/contratto.pdf", "2026-12-04 12:00:00.000", "Contratto")
	for key, hash := range map[string]string{
		"chat/fattura.xlsx": "aaa1", "uploads/fattura copia.xlsx": "aaa1", "chat/contratto.pdf": "bbb2",
	} {
		if _, err := c.Command(ctx, "UPDATE IndexedDocument SET raw_sha256 = :h WHERE source_key = :k",
			map[string]any{"h": hash, "k": key}); err != nil {
			t.Fatal(err)
		}
	}
	return s, ctx, id, c
}

func TestDocumentDetailListsTheSameBytesUnderAnotherName(t *testing.T) {
	s, ctx, id, _ := hashLibrary(t)
	for own, other := range map[string]string{
		"chat/fattura.xlsx": "uploads/fattura copia.xlsx", "uploads/fattura copia.xlsx": "chat/fattura.xlsx",
	} {
		detail, err := s.Document(ctx, id, docID(own))
		if err != nil {
			t.Fatal(err)
		}
		want := []DocumentRef{{ID: docID(other), FileName: other}}
		if !slices.Equal(detail.Duplicates, want) {
			t.Fatalf("%s duplicates = %+v, want %+v", own, detail.Duplicates, want)
		}
	}
	detail, err := s.Document(ctx, id, docID("chat/contratto.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if detail.Duplicates == nil || len(detail.Duplicates) != 0 {
		t.Fatalf("a unique document's duplicates = %#v, want an empty list", detail.Duplicates)
	}
}

func TestADocumentWithoutAHashHasNoDuplicates(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	indexDocument(t, c, "chat/a.txt", "2026-12-04 10:00:00.000", "uno")
	indexDocument(t, c, "chat/b.txt", "2026-12-04 11:00:00.000", "due")
	detail, err := s.Document(ctx, id, docID("chat/a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Duplicates) != 0 {
		t.Fatalf("two documents with no hash are duplicates of each other: %+v", detail.Duplicates)
	}
	result, err := s.List(ctx, id, ListQuery{FileType: "all", DuplicatesOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 0 {
		t.Fatalf("documents with no hash listed as duplicates: %v", keysOf(result.Rows))
	}
}

func TestDuplicatesOnlyKeepsRowsThatShareAHash(t *testing.T) {
	s, ctx, id, _ := hashLibrary(t)
	result, err := s.List(ctx, id, ListQuery{FileType: "all", DuplicatesOnly: true, Sort: "file_name"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := keysOf(result.Rows), []string{"chat/fattura.xlsx", "uploads/fattura copia.xlsx"}; !slices.Equal(got, want) || result.Total != 2 {
		t.Fatalf("duplicates only = %v (total %d), want %v", got, result.Total, want)
	}
}
