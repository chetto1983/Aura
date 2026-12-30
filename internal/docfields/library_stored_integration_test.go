//go:build arcadedb_integration

package docfields

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// storedNames are the names a library holds, in capitals, with no dot, two dots, a trailing or a
// leading dot, an accent, and no name at all.
var storedNames = []string{"A.PDF", "b.pdf", "c.tar.gz", "LEGGIMI", "file.", ".pdf", "foto.JPG", "dati.CSV",
	"x.docx.bak", "Relazione è.Docx", ""}

func storedKey(name string) string { return "chat/" + cmp.Or(name, "senza-nome") }

// storedLibrary indexes storedNames a minute apart. A.PDF, dati.CSV and Relazione è.Docx are typed
// Fattura, foto.JPG holds a suggestion, b.pdf and LEGGIMI are reviewed, c.tar.gz was reviewed and
// then reopened, x.docx.bak carries a note, and the others have no record.
func storedLibrary(t *testing.T) (*Store, context.Context, string, *arcadedb.Client, Label) {
	t.Helper()
	s, ctx, id, c := indexedLibrary(t)
	for _, ddl := range []string{"CREATE PROPERTY Passage.text STRING", "CREATE INDEX ON Passage (text) FULL_TEXT"} {
		if _, err := c.Command(ctx, ddl, nil); err != nil {
			t.Fatal(err)
		}
	}
	fattura, _ := officeLabels(t, s, ctx, id, c)
	for i, name := range storedNames {
		key := storedKey(name)
		statement := "INSERT INTO IndexedDocument SET search_document_id = :id, source_key = :k, card = :k, " +
			"size_bytes = 1024, header_pairs = [], indexed_at = :at"
		if name != "" {
			statement += ", file_name = :name"
		}
		if _, err := c.Command(ctx, statement, map[string]any{"id": docID(key), "k": key, "name": name,
			"at": fmt.Sprintf("2026-10-18 10:%02d:00.000", i)}); err != nil {
			t.Fatal(err)
		}
		mergePassage(t, c, key+"#0", key)
		text := "una lettera"
		if i%3 == 0 {
			text = "il contratto quadro"
		}
		if _, err := c.Command(ctx, "UPDATE Passage SET text = :text WHERE passage_key = :p",
			map[string]any{"text": text, "p": key + "#0"}); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(names ...string) []string {
		out := make([]string, 0, len(names))
		for _, name := range names {
			out = append(out, docID(storedKey(name)))
		}
		return out
	}
	if err := s.ApplyToDocuments(ctx, id, ids("A.PDF", "dati.CSV", "Relazione è.Docx"),
		Diff{Set: []Value{{Field: FieldType, ValueKey: fattura.ID}}}); err != nil {
		t.Fatal(err)
	}
	photo, err := s.Record(ctx, id, storedKey("foto.JPG"))
	if err != nil {
		t.Fatal(err)
	}
	onTheLists(t, s, ctx, id, "lbl-urgente")
	if _, err := s.Suggest(ctx, id, photo.RecordID, []Value{{Field: FieldTag, ValueKey: "lbl-urgente", SetBy: "rule:lbl-urgente"}}); err != nil {
		t.Fatal(err)
	}
	if err := reviewAll(s, ctx, id, ids("b.pdf", "LEGGIMI", "c.tar.gz")...); err != nil {
		t.Fatal(err)
	}
	reopen(t, c, storedKey("c.tar.gz"))
	if _, err := s.AddNote(ctx, id, docID(storedKey("x.docx.bak")), "pagato il saldo"); err != nil {
		t.Fatal(err)
	}
	markFilled(t, c)
	return s, ctx, id, c, fattura
}

// reopen clears a review the way no product action does yet: by hand, which the triggers copy.
func reopen(t *testing.T, c *arcadedb.Client, key string) {
	t.Helper()
	if _, err := c.Command(context.Background(), "UPDATE DocumentFields SET reviewed_at = null WHERE source_key = :k",
		map[string]any{"k": key}); err != nil {
		t.Fatal(err)
	}
}

// completeStored runs the completion to its mark and checks that the Store then reads it.
func completeStored(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client) {
	t.Helper()
	for range 10 {
		done, err := c.CompleteDocumentFields(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if done {
			break
		}
	}
	if stored, err := s.stored(ctx, id, c); err != nil || !stored {
		t.Fatalf("after the completion: stored %v, %v", stored, err)
	}
}

// storedQueries are every file type, alone and in the inbox, each bare and with a type, needs
// review, a content search, a note, a sort by name and a later page.
func storedQueries(fattura Label) map[string]ListQuery {
	kinds := []string{"", "documents", "all", "pdf", "word", "spreadsheet", "presentation", "text", "image", "video", "audio", "code"}
	modifiers := map[string]func(*ListQuery){
		"bare": func(*ListQuery) {},
		"type": func(q *ListQuery) {
			q.Fields = arcadedb.FieldFilter{Types: []string{fattura.ID}, IncludeUnreviewed: true}
		},
		"needs review": func(q *ListQuery) { q.NeedsReview = true },
		"content":      func(q *ListQuery) { q.Search, q.SearchMode = "contratto", "content" },
		"note":         func(q *ListQuery) { q.Note = "saldo" },
		"by name":      func(q *ListQuery) { q.Sort = "file_name" },
		"later page":   func(q *ListQuery) { q.Offset, q.Limit = 1, 2 },
	}
	out := map[string]ListQuery{}
	for _, kind := range kinds {
		for _, inbox := range []bool{false, true} {
			for name, modify := range modifiers {
				q := ListQuery{FileType: kind, Inbox: inbox}
				modify(&q)
				out[fmt.Sprintf("%q inbox=%v %s", kind, inbox, name)] = q
			}
		}
	}
	return out
}

func listAll(t *testing.T, s *Store, ctx context.Context, id string, queries map[string]ListQuery) map[string]ListResult {
	t.Helper()
	out := make(map[string]ListResult, len(queries))
	for name, q := range queries {
		result, err := s.List(ctx, id, q)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out[name] = result
	}
	return out
}

func TestStoredFiltersAnswerAsToday(t *testing.T) {
	s, ctx, id, c, fattura := storedLibrary(t)
	if stored, err := s.stored(ctx, id, c); err != nil || stored {
		t.Fatalf("before the completion: stored %v, %v", stored, err)
	}
	queries := storedQueries(fattura)
	before := listAll(t, s, ctx, id, queries)
	for name, want := range map[string]int{`"documents" inbox=false bare`: 5, `"pdf" inbox=false bare`: 3,
		`"all" inbox=false bare`: 11, `"all" inbox=true bare`: 9, `"pdf" inbox=true bare`: 2, `"image" inbox=false bare`: 1,
		`"all" inbox=false content`: 4, `"all" inbox=false note`: 1, `"all" inbox=false needs review`: 1} {
		if got := before[name].Total; got != want {
			t.Errorf("%s: total %d, want %d", name, got, want)
		}
	}

	completeStored(t, s, ctx, id, c)
	after := listAll(t, s, ctx, id, queries)
	for name := range queries {
		if got, want := asJSON(t, after[name]), asJSON(t, before[name]); got != want {
			t.Errorf("%s:\nstored %s\ntoday  %s", name, got, want)
		}
	}
}

// listedKeys lists q and returns its keys.
func listedKeys(t *testing.T, s *Store, ctx context.Context, id string, q ListQuery) []string {
	t.Helper()
	q.Limit = maxPageSize
	result, err := s.List(ctx, id, q)
	if err != nil {
		t.Fatal(err)
	}
	return keysOf(result.Rows)
}

func TestStoredFiltersFollowARenameAndAReview(t *testing.T) {
	s, ctx, id, c, _ := storedLibrary(t)
	completeStored(t, s, ctx, id, c)
	renamed := storedKey("b.pdf")
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET file_name = 'dati.xlsx' WHERE source_key = :k",
		map[string]any{"k": renamed}); err != nil {
		t.Fatal(err)
	}
	if pdf := listedKeys(t, s, ctx, id, ListQuery{FileType: "pdf"}); slices.Contains(pdf, renamed) || len(pdf) != 2 {
		t.Errorf("PDF after the rename = %v, want the two left", pdf)
	}
	if sheets := listedKeys(t, s, ctx, id, ListQuery{FileType: "spreadsheet"}); !slices.Contains(sheets, renamed) || len(sheets) != 2 {
		t.Errorf("spreadsheets after the rename = %v, want dati.CSV and the renamed one", sheets)
	}

	reviewed := storedKey("A.PDF")
	inbox := ListQuery{FileType: "all", Inbox: true}
	if keys := listedKeys(t, s, ctx, id, inbox); !slices.Contains(keys, reviewed) {
		t.Fatalf("inbox = %v, want %s in it", keys, reviewed)
	}
	if err := reviewAll(s, ctx, id, docID(reviewed)); err != nil {
		t.Fatal(err)
	}
	if keys := listedKeys(t, s, ctx, id, inbox); slices.Contains(keys, reviewed) || len(keys) != 8 {
		t.Errorf("inbox after the review = %v, want 8 without %s", keys, reviewed)
	}
	reopen(t, c, reviewed)
	if keys := listedKeys(t, s, ctx, id, inbox); !slices.Contains(keys, reviewed) || len(keys) != 9 {
		t.Errorf("inbox after the reopen = %v, want 9 with %s", keys, reviewed)
	}
	if s.state(id) != schemaComplete {
		t.Fatalf("state %d: the lists above did not read the stored form", s.state(id))
	}
}

// A stored value the names disagree with shows which form a list reads. The df_ext trigger would
// put the name's extension back at once, so it is dropped while the value is planted and then
// restored, which deletes the mark as a trigger change does; the review date has no such trigger.
func TestStoredFiltersWaitForTheMark(t *testing.T) {
	s, ctx, id, c, _ := storedLibrary(t)
	completeStored(t, s, ctx, id, c)
	planted, unreviewed := storedKey("A.PDF"), storedKey("file.")
	for _, statement := range []string{
		"DROP TRIGGER df_ext_document",
		"UPDATE IndexedDocument SET df_ext = 'zzz' WHERE source_key = '" + planted + "'",
		"UPDATE IndexedDocument SET df_reviewed_at = '2026-12-01T10:00:00Z' WHERE source_key = '" + unreviewed + "'",
	} {
		if _, err := c.Command(ctx, statement, nil); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
	if _, err := c.EnsureDocumentFieldsTriggers(ctx); err != nil {
		t.Fatal(err)
	}
	if n := countWhere(t, c, "IndexedDocument WHERE df_ext = 'zzz'"); n != 1 {
		t.Fatalf("%d documents hold the planted extension, want 1", n)
	}
	writeMark := func(version string) {
		t.Helper()
		if _, err := c.Command(ctx, "UPDATE "+arcadedb.DocumentFieldsStampType+" SET id = 'library', version = :v UPSERT WHERE id = 'library'",
			map[string]any{"v": version}); err != nil {
			t.Fatal(err)
		}
	}
	writeMark("old")

	fresh := New(s.tenants)
	pdf, inbox := ListQuery{FileType: "pdf"}, ListQuery{FileType: "all", Inbox: true}
	if keys := listedKeys(t, fresh, ctx, id, pdf); !slices.Contains(keys, planted) {
		t.Errorf("an old mark: PDF = %v, want %s found by its name", keys, planted)
	}
	if keys := listedKeys(t, fresh, ctx, id, inbox); !slices.Contains(keys, unreviewed) {
		t.Errorf("an old mark: inbox = %v, want %s, which no record reviewed", keys, unreviewed)
	}

	writeMark(arcadedb.DocumentFieldsStampVersion())
	if keys := listedKeys(t, fresh, ctx, id, pdf); slices.Contains(keys, planted) {
		t.Errorf("the current mark: PDF = %v, want %s gone with its stored zzz", keys, planted)
	}
	if keys := listedKeys(t, fresh, ctx, id, inbox); slices.Contains(keys, unreviewed) {
		t.Errorf("the current mark: inbox = %v, want %s gone with its stored date", keys, unreviewed)
	}
}

// A move on a Store that has reached the stored form takes the stored values along and leaves nothing on
// the old key: a stored inbox or file type would find a key with no object.
func TestMoveOnACompleteStoreTakesTheRowAlong(t *testing.T) {
	s, ctx, id, c, _ := storedLibrary(t)
	completeStored(t, s, ctx, id, c)
	from := storedKey("b.pdf")
	row := func(key string) map[string]any {
		t.Helper()
		rows, err := c.Query(ctx, "SELECT df_type, df_reviewed_at FROM IndexedDocument WHERE source_key = :k", map[string]any{"k": key})
		if err != nil || len(rows) != 1 {
			t.Fatalf("the document of %s = %v (err %v), want one row", key, rows, err)
		}
		return rows[0]
	}
	before := row(from)
	if before["df_reviewed_at"] == nil {
		t.Fatalf("%s carries no review date before the move: the fixture does not prove it is taken along", from)
	}
	if err := s.Move(ctx, id, from, storedKey("moved.pdf")); err != nil {
		t.Fatal(err)
	}
	if after := row(storedKey("moved.pdf")); after["df_type"] != before["df_type"] || after["df_reviewed_at"] != before["df_reviewed_at"] {
		t.Fatalf("the document after the move = %v, want %v", after, before)
	}
	if n := countWhere(t, c, "IndexedDocument WHERE source_key = '"+from+"'"); n != 0 {
		t.Fatalf("%d rows on the old key", n)
	}
}
