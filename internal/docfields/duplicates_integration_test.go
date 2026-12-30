//go:build arcadedb_integration

package docfields

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/google/uuid"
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
	for _, tc := range []struct {
		own, other string
		older      bool
	}{
		{"chat/fattura.xlsx", "uploads/fattura copia.xlsx", false},
		{"uploads/fattura copia.xlsx", "chat/fattura.xlsx", true},
	} {
		detail, err := s.Document(ctx, id, docID(tc.own))
		if err != nil {
			t.Fatal(err)
		}
		want := []Duplicate{{ID: docID(tc.other), FileName: tc.other, Older: tc.older}}
		if !slices.Equal(detail.Duplicates, want) {
			t.Fatalf("%s duplicates = %+v, want %+v", tc.own, detail.Duplicates, want)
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

// A picture is kept while its content is in the library: one of two copies trashed leaves the
// other, and a removed document's content is out before the ingest drops its row.
func TestLibraryHashesAreTheContentsStillInTheLibrary(t *testing.T) {
	s, ctx, id, c := hashLibrary(t)
	indexDocument(t, c, "chat/senza.txt", "2026-12-04 13:00:00.000", "no hash")
	holds := func(want ...string) {
		t.Helper()
		got, indexed, err := s.LibraryHashes(ctx, id)
		slices.Sort(got)
		if err != nil || !indexed || !slices.Equal(got, want) {
			t.Fatalf("hashes = %v, indexed %v, %v; want %v", got, indexed, err, want)
		}
	}
	holds("aaa1", "bbb2")
	trashed, err := s.MarkTrashed(ctx, id, "chat/fattura.xlsx", "", time.Now(), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Move(ctx, id, "chat/fattura.xlsx", trashed.TrashKey); err != nil {
		t.Fatal(err)
	}
	holds("aaa1", "bbb2")
	for _, key := range []string{"uploads/fattura copia.xlsx", "chat/contratto.pdf"} {
		if err := s.Remove(ctx, id, key); err != nil {
			t.Fatal(err)
		}
	}
	holds()
	if err := s.Move(ctx, id, trashed.TrashKey, "chat/fattura.xlsx"); err != nil {
		t.Fatal(err)
	}
	holds("aaa1")
}

func TestLibraryHashesOfAnIdentityNeverIndexed(t *testing.T) {
	s, ctx := liveStore(t)
	if hashes, indexed, err := s.LibraryHashes(ctx, uuid.NewString()); err != nil || indexed || len(hashes) != 0 {
		t.Fatalf("hashes = %v, indexed %v, %v; want an identity never indexed", hashes, indexed, err)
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

func TestTwoCopiesIndexedTogetherAreEachOlder(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	for _, key := range []string{"chat/a.pdf", "chat/b.pdf"} {
		indexDocument(t, c, key, "2026-12-04 10:00:00.000", "uguale")
		if _, err := c.Command(ctx, "UPDATE IndexedDocument SET raw_sha256 = 'ccc3' WHERE source_key = :k",
			map[string]any{"k": key}); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"chat/a.pdf", "chat/b.pdf"} {
		detail, err := s.Document(ctx, id, docID(key))
		if err != nil {
			t.Fatal(err)
		}
		if len(detail.Duplicates) != 1 || !detail.Duplicates[0].Older {
			t.Fatalf("%s duplicates = %+v, want the other one as older", key, detail.Duplicates)
		}
	}
}
