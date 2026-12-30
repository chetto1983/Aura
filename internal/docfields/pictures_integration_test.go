//go:build arcadedb_integration

package docfields

import (
	"context"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/google/uuid"
)

// arrives indexes a document with these bytes and runs the rules pass over it, as an arrival does.
func arrives(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client, key, at, hash string) {
	t.Helper()
	indexDocument(t, c, key, at, "testo")
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET raw_sha256 = :h WHERE source_key = :k", map[string]any{"h": hash, "k": key}); err != nil {
		t.Fatal(err)
	}
	runPass(t, s, ctx, id)
}

// drawAll tries every picture that is due and returns their keys, in the order they came.
func drawAll(t *testing.T, s *Store, ctx context.Context, id string) []string {
	t.Helper()
	keys := []string{}
	for range 20 {
		doc, due, err := s.PictureDue(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if !due {
			return keys
		}
		if err := s.PictureTried(ctx, id, doc); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, doc.SourceKey)
	}
	t.Fatalf("still due after 20 drawings: %v", keys)
	return nil
}

func TestThePicturesOfWhatArrivesAreDueOnce(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	arrives(t, s, ctx, id, c, "chat/a.pdf", "2026-12-30 10:00:00.000", "aaa1")
	arrives(t, s, ctx, id, c, "media/FOTO.JPG", "2026-12-30 11:00:00.000", "bbb2")
	// Neither has a page to show, and none of them is asked for.
	arrives(t, s, ctx, id, c, "chat/nota.md", "2026-12-30 12:00:00.000", "ccc3")
	arrives(t, s, ctx, id, c, "chat/voce.mp3", "2026-12-30 12:00:01.000", "ddd4")
	arrives(t, s, ctx, id, c, "chat/senza.pdf", "2026-12-30 12:00:02.000", "")

	doc, due, err := s.PictureDue(ctx, id)
	if want := (Undrawn{SourceKey: "media/FOTO.JPG", FileName: "media/FOTO.JPG", ContentHash: "bbb2"}); err != nil || !due || doc != want {
		t.Fatalf("due = %+v, %v, %v; want the newest %+v", doc, due, err, want)
	}
	if got := drawAll(t, s, ctx, id); !slices.Equal(got, []string{"media/FOTO.JPG", "chat/a.pdf"}) {
		t.Fatalf("drawn %v", got)
	}
	// Neither a restart nor the same bytes indexed again make it due.
	arrives(t, s, ctx, id, c, "chat/altro.txt", "2026-12-30 13:00:00.000", "eee5")
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET indexed_at = '2026-12-30 14:00:00.000' WHERE source_key = 'chat/a.pdf'", nil); err != nil {
		t.Fatal(err)
	}
	restarted := New(s.tenants)
	runPass(t, restarted, ctx, id)
	if got := drawAll(t, restarted, ctx, id); len(got) != 0 {
		t.Fatalf("drawn again: %v", got)
	}
	// Other bytes under the name do.
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET raw_sha256 = 'fff6' WHERE source_key = 'chat/a.pdf'", nil); err != nil {
		t.Fatal(err)
	}
	if got := drawAll(t, restarted, ctx, id); !slices.Equal(got, []string{"chat/a.pdf"}) {
		t.Fatalf("after a replacement drawn %v", got)
	}
}

// What an older Aura had indexed is drawn when somebody looks at it, not by itself.
func TestThePicturesFromBeforeAreNotDue(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	staleLibrary(t, c, 1100)
	for _, statement := range []string{
		"UPDATE IndexedDocument SET raw_sha256 = source_key LIMIT 600",
		// The library of an Aura that filled papers, and drew none.
		"UPDATE DocumentFieldsStamp SET id = 'fill' UPSERT WHERE id = 'fill'",
	} {
		if _, err := s.client(ctx, id); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Command(ctx, statement, nil); err != nil {
			t.Fatal(err)
		}
	}
	arrives(t, s, ctx, id, c, "chat/arrived.pdf", paperAt, "aaa1")
	for runPass(t, s, ctx, id).Documents > 0 {
	}
	if got := drawAll(t, s, ctx, id); !slices.Equal(got, []string{"chat/arrived.pdf"}) {
		t.Fatalf("drawn %v, want the new one alone", got)
	}
}

func TestAPictureIsNotDueBeforeTheRulesPassNorAfterTheDocumentIsGone(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	runPass(t, s, ctx, id)
	indexDocument(t, c, "chat/a.pdf", paperAt, "testo")
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET raw_sha256 = 'aaa1'", nil); err != nil {
		t.Fatal(err)
	}
	if _, due, err := s.PictureDue(ctx, id); err != nil || due {
		t.Fatalf("before the rules pass: due %v, %v", due, err)
	}
	runPass(t, s, ctx, id)
	doc, due, err := s.PictureDue(ctx, id)
	if err != nil || !due {
		t.Fatalf("after it: due %v, %v", due, err)
	}
	// Replaced while it was being drawn: what was tried is not what it is now.
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET raw_sha256 = 'bbb2'", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.PictureTried(ctx, id, doc); err != nil {
		t.Fatal(err)
	}
	if again, due, err := s.PictureDue(ctx, id); err != nil || !due || again.ContentHash != "bbb2" {
		t.Fatalf("replaced meanwhile: %+v, due %v, %v", again, due, err)
	}
	if err := s.Remove(ctx, id, "chat/a.pdf"); err != nil {
		t.Fatal(err)
	}
	if _, due, err := s.PictureDue(ctx, id); err != nil || due {
		t.Fatalf("a removed document: due %v, %v", due, err)
	}
	if _, due, err := s.PictureDue(ctx, uuid.NewString()); err != nil || due {
		t.Fatalf("an identity never indexed: due %v, %v", due, err)
	}
}
