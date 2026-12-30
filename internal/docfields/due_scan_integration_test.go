//go:build arcadedb_integration

package docfields

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// emptiedLibrary is a library where thousands of documents were deleted and a few are left, as one that
// was used for a while. The rules pass has read what is left.
func emptiedLibrary(t *testing.T, c *arcadedb.Client, made, kept int) {
	t.Helper()
	ctx := context.Background()
	for from := 0; from < made; from += 1000 {
		rows := make([]map[string]any, 0, 1000)
		for i := from; i < from+1000; i++ {
			key := fmt.Sprintf("chat/%05d.pdf", i)
			rows = append(rows, map[string]any{"search_document_id": docID(key), "source_key": key, "file_name": key[len("chat/"):],
				"size_bytes": 1024, "header_pairs": []string{}, "indexed_at": paperAt, "n": i})
		}
		if _, err := c.Command(ctx, "INSERT INTO IndexedDocument CONTENT :rows", map[string]any{"rows": rows}); err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		"UPDATE IndexedDocument SET df_passed_at = indexed_at WHERE df_passed_at IS NULL LIMIT 2000",
		fmt.Sprintf("DELETE FROM IndexedDocument WHERE n >= %d LIMIT 2000", kept),
	} {
		for done := 2000; done >= 2000; {
			rows, err := c.Command(ctx, statement, nil)
			if err != nil {
				t.Fatal(err)
			}
			done = affected(rows)
		}
	}
}

// Asked as an AND of ORs in one WHERE, the next paper took 1.9 s with 6,000 documents deleted and more
// than the client waits, 30 s, with 20,000 (measured 2026-12-30 on 26.12.1); asked in one scan, a few
// milliseconds. The bound is wide for a slow machine.
func TestTheNextPaperIsFoundAfterThousandsOfDeletions(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	if _, err := s.client(ctx, id); err != nil {
		t.Fatal(err)
	}
	// The library is opened while it is empty, so that nothing in it is from before.
	if _, err := s.FillDue(ctx, id, 1, both); err != nil {
		t.Fatal(err)
	}
	emptiedLibrary(t, c, 20_000, 40)

	within := func(what string, run func() error) {
		t.Helper()
		start := time.Now()
		if err := run(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%s took %s", what, took)
		}
	}
	var docs []DocumentText
	within("the next paper to fill", func() (err error) {
		docs, err = s.FillDue(ctx, id, 1, both)
		return err
	})
	if len(docs) != 1 || docs[0].SourceKey != "chat/00000.pdf" {
		t.Fatalf("due = %+v", docs)
	}
	within("writing its fields", func() error { return s.Fill(ctx, id, docs[0], Filling{}) })
	within("the papers the rules pass has to read", func() error {
		due, err := documentsDue(ctx, c, passBatch)
		if len(due) != 0 {
			t.Errorf("%d papers due for the rules", len(due))
		}
		return err
	})
	if n := countWhere(t, c, "IndexedDocument WHERE df_fill = 'filled'"); n != 1 {
		t.Fatalf("%d papers filled", n)
	}
}
