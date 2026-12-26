//go:build arcadedb_integration

package docfields

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// staleLibrary writes documents stamped by an older Aura's triggers, and records whose
// stamp_version names those triggers: the library an update finds.
func staleLibrary(t *testing.T, c *arcadedb.Client, n int) {
	t.Helper()
	ctx := context.Background()
	if err := c.EnsureDocumentFieldsTypes(ctx); err != nil {
		t.Fatal(err)
	}
	var documents, records []map[string]any
	for i := range n {
		key := fmt.Sprintf("chat/stale-%04d.pdf", i)
		documents = append(documents, map[string]any{"search_document_id": docID(key), "source_key": key,
			"file_name": fmt.Sprintf("stale-%04d.pdf", i), "card": "", "size_bytes": 1024, "header_pairs": []string{},
			"indexed_at": "2026-10-18 10:00:00.000", "df_passed_at": "2026-10-18 10:00:00.000",
			"df_type": "lbl-fattura", "df_type_ok": "lbl-fattura", "df_stamped": true})
		record := map[string]any{"source_key": key, "record_id": fmt.Sprintf("r-%04d", i), "type": "lbl-fattura",
			"type_ok": "lbl-fattura", "stamp_version": "stale"}
		if i%4 == 0 {
			record["reviewed_at"] = "2026-12-01T10:00:00Z"
		}
		records = append(records, record)
	}
	for statement, rows := range map[string][]map[string]any{
		"INSERT INTO IndexedDocument CONTENT :rows": documents, "INSERT INTO DocumentFields CONTENT :rows": records,
	} {
		if _, err := c.Command(ctx, statement, map[string]any{"rows": rows}); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

// countWhere counts a type's rows that match where.
func countWhere(t *testing.T, c *arcadedb.Client, from string) int {
	t.Helper()
	rows, err := c.Query(context.Background(), "SELECT count(*) AS n FROM "+from, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("count of %s = %v, want one row", from, rows)
	}
	n, ok := rows[0]["n"].(float64)
	if !ok {
		t.Fatalf("count of %s = %v (%T), want a number", from, rows[0]["n"], rows[0]["n"])
	}
	return int(n)
}

// countBatches wraps the completion's seam to count the batches each pass runs.
func countBatches(t *testing.T) *int {
	t.Helper()
	saved := runCompleteBatch
	t.Cleanup(func() { runCompleteBatch = saved })
	calls := 0
	runCompleteBatch = func(c *arcadedb.Client, ctx context.Context) (bool, error) {
		calls++
		return saved(c, ctx)
	}
	return &calls
}

func TestFirstRequestDoesNotWaitForCompletion(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	staleLibrary(t, c, 1200)
	logged := scanWarnings(t)
	calls := countBatches(t)

	result, err := s.List(ctx, id, ListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1200 || result.Facets["type"]["lbl-fattura"] != 1200 {
		t.Fatalf("first list: total %d, types %v; want today's 1200", result.Total, result.Facets["type"])
	}
	if stale := countWhere(t, c, "DocumentFields WHERE stamp_version = 'stale'"); stale != 1200 {
		t.Fatalf("the first request completed %d records: want it to answer before any", 1200-stale)
	}

	passes := 0
	for ; passes < 10; passes++ {
		if stored, err := s.stored(ctx, id, c); err != nil || stored {
			break
		}
		before := *calls
		pass, err := s.RunPass(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if done, _ := s.stored(ctx, id, c); pass.Completing == done {
			t.Fatalf("pass %d: Completing %v with the library stored %v", passes, pass.Completing, done)
		}
		if ran := *calls - before; ran > completeBatchesPerTick {
			t.Fatalf("pass %d ran %d batches, want at most %d", passes, ran, completeBatchesPerTick)
		}
		if passes == 0 && countWhere(t, c, "DocumentFields WHERE stamp_version = 'stale'") == 0 {
			t.Fatal("one pass completed the whole library: want it spread over the ticks")
		}
	}
	if stored, err := s.stored(ctx, id, c); err != nil || !stored {
		t.Fatalf("after %d passes: stored %v, %v", passes, stored, err)
	}
	if *calls < 3 {
		t.Fatalf("%d batches; 1,200 records take at least 500 + 500 + 200", *calls)
	}
	if n := countWhere(t, c, "IndexedDocument WHERE df_ext IS NULL OR df_ext <> 'pdf'"); n != 0 {
		t.Fatalf("%d documents without their extension", n)
	}
	if n := countWhere(t, c, "IndexedDocument WHERE df_reviewed_at IS NOT NULL"); n != 300 {
		t.Fatalf("%d documents carry a review date, want the 300 reviewed", n)
	}
	lines := strings.Count(logged.String(), "document library complete")
	if lines != 1 || !strings.Contains(logged.String(), "identity="+id) ||
		!strings.Contains(logged.String(), "triggers="+arcadedb.DocumentFieldsStampVersion()) {
		t.Fatalf("log: want one completion line naming the identity and the version, got %d:\n%s", lines, logged)
	}
	ran := *calls
	if pass, err := s.RunPass(ctx, id); err != nil || *calls != ran || pass.Completing {
		t.Fatalf("a pass on a complete library: %v, %d batches, completing %v; want none", err, *calls-ran, pass.Completing)
	}
	// A new process finds the mark: it reads it once and runs no batch.
	restarted := New(s.tenants)
	if _, err := restarted.RunPass(ctx, id); err != nil || *calls != ran || restarted.state(id) != schemaComplete {
		t.Fatalf("a new process on a complete library: %v, %d batches, state %d; want the mark read and no batch",
			err, *calls-ran, restarted.state(id))
	}
}

func TestPassStillSuggestsWhenABatchFails(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	fattura, _ := officeLabels(t, s, ctx, id, c)
	indexDocument(t, c, "chat/f1.xlsx", "2026-10-18 10:00:00.000", "Fattura per servizi")
	refused := errors.New("refused: the ingest holds the row")
	saved := runCompleteBatch
	t.Cleanup(func() { runCompleteBatch = saved })
	runCompleteBatch = func(c *arcadedb.Client, ctx context.Context) (bool, error) {
		runCompleteBatch = saved
		return false, refused
	}

	result, err := s.RunPass(ctx, id)
	if !errors.Is(err, refused) || result.Documents != 1 || result.Suggested == 0 {
		t.Fatalf("pass with a failed batch: %+v, %v; want the suggestion and the batch's error", result, err)
	}
	f, err := s.Record(ctx, id, "chat/f1.xlsx")
	if err != nil || f.value(FieldType).ValueKey != fattura.ID {
		t.Fatalf("type = %+v, %v; want the rule's Fattura", f.value(FieldType), err)
	}
	if stored, err := s.stored(ctx, id, c); err != nil || stored {
		t.Fatalf("after the failed batch: stored %v, %v; want no mark", stored, err)
	}
	if _, err := s.RunPass(ctx, id); err != nil {
		t.Fatal(err)
	}
	if stored, err := s.stored(ctx, id, c); err != nil || !stored {
		t.Fatalf("the next pass: stored %v, %v; want the library complete", stored, err)
	}
}

func TestLibraryWithNothingIngested(t *testing.T) {
	s, ctx := liveStore(t)
	id := uuid.NewString()
	result, err := s.List(ctx, id, ListQuery{})
	if err != nil || result.Total != 0 || len(result.Rows) != 0 {
		t.Fatalf("list: %+v, %v; want nothing and no error", result, err)
	}
	if _, err := s.RunPass(ctx, id); err != nil {
		t.Fatalf("pass: %v", err)
	}
	c, err := s.client(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if stored, err := s.stored(ctx, id, c); err != nil || stored {
		t.Fatalf("stored %v, %v; want false", stored, err)
	}
}
