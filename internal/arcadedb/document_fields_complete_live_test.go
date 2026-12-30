//go:build arcadedb_integration

package arcadedb

import (
	"context"
	"fmt"
	"maps"
	"testing"
)

func indexedTypes(t *testing.T, c *Client) {
	t.Helper()
	for _, ddl := range []string{"CREATE VERTEX TYPE Passage IF NOT EXISTS", "CREATE VERTEX TYPE IndexedDocument IF NOT EXISTS"} {
		mustCommand(t, c, ddl)
	}
}

// The extension follows the name whichever way a document is written: an INSERT, or CocoIndex's
// MERGE, which since 26.12.1 creates the node with its properties in one write.
func TestDocumentFieldsExtensionFollowsTheName(t *testing.T) {
	c, ctx := disposableArcadeClient(t), context.Background()
	indexedTypes(t, c)
	if ready, err := c.EnsureDocumentFieldsSchema(ctx); err != nil || !ready {
		t.Fatalf("ready %v, err %v", ready, err)
	}
	names := map[string]string{
		"Offerta.PDF": "pdf", "LEGGIMI": "", "archivio.tar.GZ": "gz", "file.": "", ".pdf": "pdf", "Fattura è.Docx": "docx",
	}
	i := 0
	for name, want := range names {
		i++
		inserted, merged := fmt.Sprintf("ins-%d", i), fmt.Sprintf("mrg-%d", i)
		if _, err := c.Command(ctx, "INSERT INTO IndexedDocument SET search_document_id = :id, file_name = :name",
			map[string]any{"id": inserted, "name": name}); err != nil {
			t.Fatal(err)
		}
		mergeDocumentProps(t, c, merged, map[string]any{"file_name": name, "card": "a card"})
		assertExtension(t, c, inserted, want)
		assertExtension(t, c, merged, want)
	}
	mustCommand(t, c, "INSERT INTO IndexedDocument SET search_document_id = 'ins-nameless'")
	mergeDocumentProps(t, c, "mrg-nameless", map[string]any{"card": "a card"})
	assertExtension(t, c, "ins-nameless", "")
	assertExtension(t, c, "mrg-nameless", "")

	mustCommand(t, c, "UPDATE IndexedDocument SET file_name = 'dati.XLSX' WHERE search_document_id = 'ins-1'")
	mergeDocumentProps(t, c, "mrg-1", map[string]any{"file_name": "dati.XLSX"})
	assertExtension(t, c, "ins-1", "xlsx")
	assertExtension(t, c, "mrg-1", "xlsx")
	mustCommand(t, c, "UPDATE IndexedDocument SET card = 'another card' WHERE search_document_id = 'ins-1'")
	assertExtension(t, c, "ins-1", "xlsx")
	nulls, err := c.Query(ctx, "SELECT count(*) AS n FROM IndexedDocument WHERE df_ext IS NULL", nil)
	if err != nil || rowInt(nulls[0], "n") != 0 {
		t.Fatalf("documents with no df_ext: %v, %v; want none", nulls, err)
	}
}

// The review date is the document's alone: its passages never carry it.
func TestDocumentFieldsReviewDateIsProjected(t *testing.T) {
	c, ctx := disposableArcadeClient(t), context.Background()
	indexedTypes(t, c)
	if ready, err := c.EnsureDocumentFieldsSchema(ctx); err != nil || !ready {
		t.Fatalf("ready %v, err %v", ready, err)
	}
	const reviewed = "2026-12-13T09:41:07.123456789Z"
	params := map[string]any{"at": reviewed}
	if _, err := c.Command(ctx, "INSERT INTO DocumentFields SET source_key = 'chat/r.pdf', record_id = 'r-r', reviewed_at = :at", params); err != nil {
		t.Fatal(err)
	}
	mergePassage(t, c, "r#0", "chat/r.pdf", "reviewed")
	mergeDocument(t, c, "doc-r", "chat/r.pdf")
	assertReviewDate(t, c, "chat/r.pdf", reviewed)

	mustCommand(t, c, "UPDATE DocumentFields SET reviewed_at = null WHERE record_id = 'r-r'")
	assertReviewDate(t, c, "chat/r.pdf", unset)
	if _, err := c.Command(ctx, "UPDATE DocumentFields SET reviewed_at = :at WHERE record_id = 'r-r'", params); err != nil {
		t.Fatal(err)
	}
	assertReviewDate(t, c, "chat/r.pdf", reviewed)
	mustCommand(t, c, "DELETE FROM DocumentFields WHERE record_id = 'r-r'")
	assertReviewDate(t, c, "chat/r.pdf", unset)

	// A move: the record goes to the new key first, and the old key's rows are cleared.
	if _, err := c.Command(ctx, "INSERT INTO DocumentFields SET source_key = 'chat/r.pdf', record_id = 'r-r', reviewed_at = :at", params); err != nil {
		t.Fatal(err)
	}
	assertReviewDate(t, c, "chat/r.pdf", reviewed)
	mustCommand(t, c, "UPDATE DocumentFields SET source_key = 'chat/moved.pdf' WHERE record_id = 'r-r'")
	assertReviewDate(t, c, "chat/r.pdf", reviewed)
	for _, statement := range ClearDocumentFields(":old") {
		if _, err := c.Command(ctx, statement, map[string]any{"old": "chat/r.pdf"}); err != nil {
			t.Fatal(err)
		}
	}
	assertReviewDate(t, c, "chat/r.pdf", unset)
	// The document indexed under the new key after the move is stamped at its creation.
	mergePassage(t, c, "moved#0", "chat/moved.pdf", "moved")
	mergeDocument(t, c, "doc-moved", "chat/moved.pdf")
	assertReviewDate(t, c, "chat/moved.pdf", reviewed)
}

// The fixture's batches are known: 1,100 records, 300 of them reviewed, and 2,300 documents, 1,200
// of which have no record, all written before the triggers, as an old library was.
func TestDocumentFieldsCompleteInBatches(t *testing.T) {
	c, ctx := disposableArcadeClient(t), context.Background()
	indexedTypes(t, c)
	if err := c.EnsureDocumentFieldsTypes(ctx); err != nil {
		t.Fatal(err)
	}
	oldLibrary(t, c, 1100, 300, 1200)
	if ready, err := c.EnsureDocumentFieldsTriggers(ctx); err != nil || !ready {
		t.Fatalf("ready %v, err %v", ready, err)
	}
	assertCount(t, c, "DocumentFields WHERE stamp_version IS NOT NULL", 0)
	assertComplete(t, c, false)

	version := DocumentFieldsStampVersion()
	// After each call: the records still stamped under other triggers, and the documents with no
	// df_ext, which the cascade of a re-stamped record fills before the walk reaches the others.
	remaining := [][2]int{{600, 1800}, {100, 1300}, {0, 700}, {0, 200}, {0, 0}}
	steps := 0
	for ; ; steps++ {
		done, err := c.CompleteDocumentFields(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if steps >= len(remaining) {
			t.Fatalf("call %d: the completion has not finished after %d calls", steps+1, len(remaining))
		}
		assertCount(t, c, "DocumentFields WHERE stamp_version IS NULL OR stamp_version <> '"+version+"'", remaining[steps][0])
		assertCount(t, c, "IndexedDocument WHERE df_ext IS NULL", remaining[steps][1])
		if done {
			break
		}
		if steps == 0 {
			reviewAcrossTheFrontier(t, c, version)
		}
		assertComplete(t, c, false)
	}
	if steps != 4 {
		t.Fatalf("the completion answered false %d times, want 4: 500 + 500 + 100 records, then 500 + 500 + 200 documents", steps)
	}
	assertCount(t, c, "DocumentFields WHERE stamp_version IS NULL OR stamp_version <> '"+version+"'", 0)
	assertCount(t, c, "IndexedDocument WHERE df_ext IS NULL", 0)
	assertCount(t, c, "IndexedDocument WHERE df_ext <> 'pdf'", 0)
	assertReviewDatesMatch(t, c)
	assertComplete(t, c, true)

	mustCommand(t, c, "UPDATE DocumentFieldsStamp SET version = 'old' WHERE id = 'library'")
	assertComplete(t, c, false)
	if done, err := c.CompleteDocumentFields(ctx); err != nil || !done {
		t.Fatalf("a complete library: done %v, err %v", done, err)
	}
	assertComplete(t, c, true)
	assertCount(t, c, "DocumentFieldsStamp", 1)

	mustCommand(t, c, "INSERT INTO DocumentFieldsStamp SET id = 'fill'")
	mustCommand(t, c, "DROP TRIGGER df_ext_document")
	mustCommand(t, c, "CREATE TRIGGER df_ext_document AFTER UPDATE ON TYPE IndexedDocument EXECUTE SQL 'SELECT 1'")
	if ready, err := c.EnsureDocumentFieldsTriggers(ctx); err != nil || !ready {
		t.Fatalf("ready %v, err %v", ready, err)
	}
	assertCount(t, c, "DocumentFieldsStamp WHERE id = 'library'", 0)
	assertCount(t, c, "DocumentFieldsStamp WHERE id = 'fill'", 1)
	assertComplete(t, c, false)
}

// oldLibrary writes documents and records with no df_* and no stamp_version, the way a library
// indexed before the triggers is found.
func oldLibrary(t *testing.T, c *Client, records, reviewed, unrecorded int) {
	t.Helper()
	var documents, fields []map[string]any
	for i := range records + unrecorded {
		key := fmt.Sprintf("chat/doc-%04d.pdf", i)
		documents = append(documents, map[string]any{"search_document_id": fmt.Sprintf("doc-%04d", i), "source_key": key,
			"file_name": fmt.Sprintf("doc-%04d.PDF", i)})
		if i >= records {
			continue
		}
		record := map[string]any{"source_key": key, "record_id": fmt.Sprintf("r-%04d", i), "type": "lbl-fattura"}
		if i*reviewed%records < reviewed { // spread through the library, so every batch holds some
			record["reviewed_at"] = fmt.Sprintf("2026-12-%02dT10:00:00.%09dZ", 1+i%28, i)
		}
		fields = append(fields, record)
	}
	for statement, rows := range map[string][]map[string]any{
		"INSERT INTO IndexedDocument CONTENT :rows": documents, "INSERT INTO DocumentFields CONTENT :rows": fields,
	} {
		if _, err := c.Command(context.Background(), statement, map[string]any{"rows": rows}); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	assertCount(t, c, "IndexedDocument", records+unrecorded)
	assertCount(t, c, "DocumentFields", records)
	assertCount(t, c, "DocumentFields WHERE reviewed_at IS NOT NULL", reviewed)
	assertCount(t, c, "IndexedDocument WHERE df_stamped IS NOT NULL OR df_ext IS NOT NULL", 0)
}

// reviewAcrossTheFrontier reviews and reopens a record on each side of the first batch: one the
// re-stamp already wrote, which only the live triggers carry, and one it has yet to reach.
func reviewAcrossTheFrontier(t *testing.T, c *Client, version string) {
	t.Helper()
	pick := func(where string) string {
		rows, err := c.Query(context.Background(), "SELECT record_id FROM DocumentFields WHERE "+where+" LIMIT 1",
			map[string]any{"version": version})
		if err != nil || len(rows) != 1 {
			t.Fatalf("pick %s: %v, %v", where, rows, err)
		}
		return fmt.Sprint(rows[0]["record_id"])
	}
	stamped, unstamped := "stamp_version = :version", "stamp_version IS NULL"
	for _, edit := range []string{
		"UPDATE DocumentFields SET reviewed_at = '2026-12-13T08:00:00Z' WHERE record_id = '" + pick(stamped+" AND reviewed_at IS NULL") + "'",
		"UPDATE DocumentFields SET reviewed_at = '2026-12-13T08:00:01Z' WHERE record_id = '" + pick(unstamped+" AND reviewed_at IS NULL") + "'",
		"UPDATE DocumentFields SET reviewed_at = null WHERE record_id = '" + pick(stamped+" AND reviewed_at IS NOT NULL") + "'",
		"UPDATE DocumentFields SET reviewed_at = null WHERE record_id = '" + pick(unstamped+" AND reviewed_at IS NOT NULL") + "'",
	} {
		mustCommand(t, c, edit)
	}
}

// assertReviewDatesMatch checks every document carries its record's review date, and no other
// document carries one.
func assertReviewDatesMatch(t *testing.T, c *Client) {
	t.Helper()
	read := func(statement string) map[string]string {
		rows, err := c.Query(context.Background(), statement, nil)
		if err != nil {
			t.Fatal(err)
		}
		out := make(map[string]string, len(rows))
		for _, row := range rows {
			out[fmt.Sprint(row["source_key"])] = fmt.Sprint(row["at"])
		}
		return out
	}
	want := read("SELECT source_key, reviewed_at AS at FROM DocumentFields WHERE reviewed_at IS NOT NULL")
	got := read("SELECT source_key, df_reviewed_at AS at FROM IndexedDocument WHERE df_reviewed_at IS NOT NULL")
	if len(want) != 300 || !maps.Equal(got, want) {
		t.Fatalf("%d reviewed documents carry their date, want the %d reviewed records' dates", len(got), len(want))
	}
}

func assertComplete(t *testing.T, c *Client, want bool) {
	t.Helper()
	if complete, err := c.DocumentFieldsComplete(context.Background()); err != nil || complete != want {
		t.Fatalf("DocumentFieldsComplete = %v, %v; want %v", complete, err, want)
	}
}

func assertCount(t *testing.T, c *Client, from string, want int) {
	t.Helper()
	rows, err := c.Query(context.Background(), "SELECT count(*) AS n FROM "+from, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := rowInt(rows[0], "n"); got != int64(want) {
		t.Fatalf("count FROM %s = %d, want %d", from, got, want)
	}
}

func assertExtension(t *testing.T, c *Client, id, want string) {
	t.Helper()
	rows, err := c.Query(context.Background(), "SELECT df_ext FROM IndexedDocument WHERE search_document_id = :id", map[string]any{"id": id})
	if err != nil || len(rows) != 1 {
		t.Fatalf("%s: %v, %v", id, rows, err)
	}
	if rows[0]["df_ext"] != want {
		t.Fatalf("%s: df_ext = %#v, want %q", id, rows[0]["df_ext"], want)
	}
}

// assertReviewDate reads df_reviewed_at on a key's document, and checks its passages carry none.
func assertReviewDate(t *testing.T, c *Client, sourceKey, want string) {
	t.Helper()
	for typeName, wantHere := range map[string]string{"IndexedDocument": want, "Passage": unset} {
		rows, err := c.Query(context.Background(), "SELECT df_reviewed_at FROM "+typeName+" WHERE source_key = :k", map[string]any{"k": sourceKey})
		if err != nil || len(rows) == 0 {
			t.Fatalf("%s %s: %v, %v", typeName, sourceKey, rows, err)
		}
		for _, row := range rows {
			if got := fmt.Sprint(row["df_reviewed_at"]); got != wantHere {
				t.Fatalf("%s %s: df_reviewed_at = %s, want %s", typeName, sourceKey, got, wantHere)
			}
		}
	}
}

func mergeDocumentProps(t *testing.T, c *Client, id string, props map[string]any) {
	t.Helper()
	if _, err := c.Write(context.Background(), "MERGE (n:IndexedDocument {search_document_id: $key_0}) SET n += $props",
		map[string]any{"key_0": id, "props": props}); err != nil {
		t.Fatalf("merge document %s: %v", id, err)
	}
}
