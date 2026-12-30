//go:build arcadedb_integration

package docfields

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/docfields/rules"
	"github.com/chetto1983/aura/internal/documents"
)

const (
	oldKey      = "chat/scan0001.pdf"
	newKey      = "chat/Fattura marzo.pdf"
	reindexedAt = "2026-12-28 12:00:00.000"
)

// ingestedLibrary is a library whose rows are named, and written, as the ingest does.
func ingestedLibrary(t *testing.T) (*Store, context.Context, string, *arcadedb.Client) {
	t.Helper()
	s, ctx, id, c := indexedLibrary(t)
	for _, ddl := range []string{
		"CREATE PROPERTY IndexedDocument.search_document_id IF NOT EXISTS STRING",
		"CREATE INDEX IF NOT EXISTS ON IndexedDocument (search_document_id) UNIQUE",
	} {
		if _, err := c.Command(ctx, ddl, nil); err != nil {
			t.Fatal(err)
		}
	}
	return s, ctx, id, c
}

func idOf(t *testing.T, identityID, key string) string {
	t.Helper()
	id, err := documents.SearchDocumentID(identityID, "s3", key)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// ingest writes one object's row and passage as CocoIndex does (connectors/neo4j/_cypher.py,
// build_node_upsert): what is on the row beside the ingest's own properties stays.
func ingest(t *testing.T, c *arcadedb.Client, identityID, key, name, at string) {
	t.Helper()
	if _, err := c.Write(context.Background(), "MERGE (n:IndexedDocument {search_document_id: $key_0}) SET n += $props",
		map[string]any{"key_0": idOf(t, identityID, key), "props": map[string]any{"source_key": key, "file_name": name, "size_bytes": 10,
			"raw_sha256": "sha", "normalized_text_sha256": "text", "header_pairs": []string{}, "indexed_at": at}}); err != nil {
		t.Fatal(err)
	}
	mergePassage(t, c, key+"#0", key)
	if _, err := c.Command(context.Background(), "UPDATE Passage SET text = 'Fattura n. 7', ordinal = 0 WHERE passage_key = :p", map[string]any{"p": key + "#0"}); err != nil {
		t.Fatal(err)
	}
}

// forget is what the ingest does for an object that left the bucket: it deletes by the row's own id.
func forget(t *testing.T, c *arcadedb.Client, identityID, key string) {
	t.Helper()
	for from, params := range map[string]map[string]any{
		"IndexedDocument WHERE search_document_id = :k": {"k": idOf(t, identityID, key)},
		"Passage WHERE passage_key = :k":                {"k": key + "#0"},
	} {
		if _, err := c.Command(context.Background(), "DELETE FROM "+from, params); err != nil {
			t.Fatal(err)
		}
	}
}

func rename(t *testing.T, s *Store, ctx context.Context, id, from, to string) {
	t.Helper()
	if err := s.Move(ctx, id, from, to); err != nil {
		t.Fatal(err)
	}
}

func filledScan(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client) {
	t.Helper()
	ingest(t, c, id, oldKey, "scan0001.pdf", paperAt)
	runPass(t, s, ctx, id)
	doc, due := onlyDue(t, s, ctx, id, both)
	if !due {
		t.Fatal("the scan is not due after the rules pass")
	}
	fill(t, s, ctx, id, doc, []Value{foundType("Fattura")}, []Value{foundDate("2026-04-14")})
}

// The ingest reads the new key in its own time, and a scan's pages with a model: until then the paper is
// in the library under its new name, with all it had.
func TestARenamedPaperIsInTheLibraryAtOnce(t *testing.T) {
	s, ctx, id, c := ingestedLibrary(t)
	filledScan(t, s, ctx, id, c)
	was := idOf(t, id, oldKey)
	if err := s.ApplyToDocuments(ctx, id, []string{was}, Diff{Set: []Value{{Field: FieldDocumentDate, ValueKey: "2026-04-14"}}, OwnPage: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddNote(ctx, id, was, "Richiamare Zanetti"); err != nil {
		t.Fatal(err)
	}
	before, err := s.Document(ctx, id, was)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed, err := s.ReviewDocument(ctx, id, was, refsOf(before.Values)); err != nil || !confirmed {
		t.Fatalf("confirmed %v, %v", confirmed, err)
	}
	before, err = s.Document(ctx, id, was)
	if err != nil {
		t.Fatal(err)
	}

	rename(t, s, ctx, id, oldKey, newKey)

	is := idOf(t, id, newKey)
	holds := func(when string) {
		t.Helper()
		after, err := s.Document(ctx, id, is)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		if after.FileName != "Fattura marzo.pdf" || after.SourceKey != newKey || after.RecordID != before.RecordID ||
			after.ReviewedAt == nil || len(after.Values) != 2 || after.Fill != fillFilled || after.RawSHA256 != "sha" ||
			len(after.History) != len(before.History)+1 {
			t.Fatalf("%s: %+v, want what %+v had", when, after, before)
		}
		if notes, err := s.Notes(ctx, id, is); err != nil || len(notes) != 1 {
			t.Fatalf("%s: notes %v, %v", when, notes, err)
		}
		if _, err := s.Document(ctx, id, was); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: the old address answers %v, want ErrNotFound", when, err)
		}
		if keys := listedKeys(t, s, ctx, id, ListQuery{Search: "fattura marzo", SearchMode: "name"}); !slices.Equal(keys, []string{newKey}) {
			t.Fatalf("%s: found by its title: %v", when, keys)
		}
		if keys := listedKeys(t, s, ctx, id, ListQuery{}); !slices.Equal(keys, []string{newKey}) {
			t.Fatalf("%s: the library is %v", when, keys)
		}
		if _, due := onlyDue(t, s, ctx, id, both); due {
			t.Fatalf("%s: a confirmed paper is read again", when)
		}
	}
	holds("before the ingest")
	ingest(t, c, id, newKey, "Fattura marzo.pdf", reindexedAt)
	forget(t, c, id, oldKey)
	runPass(t, s, ctx, id)
	holds("after the ingest")
}

// One that waits keeps waiting, and the same bytes with the same text cost no second reading.
func TestARenamedPaperStillWaitsToBeChecked(t *testing.T) {
	s, ctx, id, c := ingestedLibrary(t)
	filledScan(t, s, ctx, id, c)
	rename(t, s, ctx, id, oldKey, newKey)
	waits := func(when string) {
		t.Helper()
		if keys := listedKeys(t, s, ctx, id, ListQuery{Inbox: true}); !slices.Equal(keys, []string{newKey}) {
			t.Fatalf("%s: to check = %v", when, keys)
		}
		if _, due := onlyDue(t, s, ctx, id, both); due {
			t.Fatalf("%s: it is read again", when)
		}
	}
	waits("before the ingest")
	ingest(t, c, id, newKey, "Fattura marzo.pdf", reindexedAt)
	forget(t, c, id, oldKey)
	runPass(t, s, ctx, id)
	waits("after the ingest")
}

// Its text is still under the old key: read now, it would pass for a paper with nothing in it, for good.
func TestAPaperRenamedBeforeItWasFilledIsFilledOnceTheIngestHasReadIt(t *testing.T) {
	s, ctx, id, c := ingestedLibrary(t)
	ingest(t, c, id, oldKey, "scan0001.pdf", paperAt)
	runPass(t, s, ctx, id)
	being, due := onlyDue(t, s, ctx, id, both)
	if !due {
		t.Fatal("the scan is not due")
	}
	rename(t, s, ctx, id, oldKey, newKey)
	fill(t, s, ctx, id, being, []Value{foundType("Fattura")}, nil)
	if f, held := recordOf(t, c, oldKey); held {
		t.Fatalf("the fill under way left %+v on the old key", f)
	}
	runPass(t, s, ctx, id)
	if doc, due := onlyDue(t, s, ctx, id, both); due {
		t.Fatalf("read before the ingest has its text: %+v", doc)
	}
	ingest(t, c, id, newKey, "Fattura marzo.pdf", reindexedAt)
	forget(t, c, id, oldKey)
	runPass(t, s, ctx, id)
	if doc, due := onlyDue(t, s, ctx, id, both); !due || doc.SourceKey != newKey || doc.Text == "" {
		t.Fatalf("due %v, %+v", due, doc)
	}
}

func TestAPaperRenamedAgainBackOrTrashedBeforeTheIngest(t *testing.T) {
	for name, tc := range map[string]struct {
		keys []string
		want []string
	}{
		"renamed twice":    {[]string{oldKey, newKey, "chat/terza.pdf"}, []string{"chat/terza.pdf"}},
		"renamed back":     {[]string{oldKey, newKey, oldKey}, []string{oldKey}},
		"then trashed":     {[]string{oldKey, newKey, TrashPrefix + "r1/" + newKey}, []string{}},
		"trashed as it is": {[]string{oldKey, TrashPrefix + "r1/" + oldKey}, []string{oldKey}},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, c := ingestedLibrary(t)
			filledScan(t, s, ctx, id, c)
			for i := range tc.keys[1:] {
				rename(t, s, ctx, id, tc.keys[i], tc.keys[i+1])
			}
			// The row of a trashed paper the ingest has read is the ingest's to delete.
			if keys := listedKeys(t, s, ctx, id, ListQuery{}); !slices.Equal(keys, tc.want) {
				t.Fatalf("the library is %v, want %v", keys, tc.want)
			}
		})
	}
	// Until then its row is no paper of any type, and nobody confirmed it: a list by type, or of what
	// was checked, would show a file that is in the trash.
	t.Run("trashed once confirmed", func(t *testing.T) {
		s, ctx, id, c := ingestedLibrary(t)
		filledScan(t, s, ctx, id, c)
		was := idOf(t, id, oldKey)
		doc, err := s.Document(ctx, id, was)
		if err != nil {
			t.Fatal(err)
		}
		if confirmed, err := s.ReviewDocument(ctx, id, was, refsOf(doc.Values)); err != nil || !confirmed {
			t.Fatalf("confirmed %v, %v", confirmed, err)
		}
		row := func() map[string]any {
			t.Helper()
			rows, err := c.Query(ctx, "SELECT df_type, df_reviewed_at FROM IndexedDocument WHERE source_key = :k", map[string]any{"k": oldKey})
			if err != nil || len(rows) != 1 {
				t.Fatalf("the paper's row = %v, %v", rows, err)
			}
			return rows[0]
		}
		if held := row(); held["df_type"] == nil || held["df_reviewed_at"] == nil {
			t.Fatalf("the row before the trash = %v, want a type and a review date", held)
		}
		rename(t, s, ctx, id, oldKey, TrashPrefix+"r1/"+oldKey)
		if left := row(); left["df_type"] != nil || left["df_reviewed_at"] != nil {
			t.Fatalf("the row of the trashed paper = %v, want neither", left)
		}
	})
	t.Run("then deleted for good", func(t *testing.T) {
		s, ctx, id, c := ingestedLibrary(t)
		filledScan(t, s, ctx, id, c)
		rename(t, s, ctx, id, oldKey, newKey)
		if err := s.Remove(ctx, id, newKey); err != nil {
			t.Fatal(err)
		}
		if n := countWhere(t, c, "IndexedDocument"); n != 0 {
			t.Fatalf("%d rows nobody will delete", n)
		}
	})
}

// A rename that fails half way takes the row back. A chat's paper is called by its metadata and not by its
// key, which is an id, and the ingest has nothing new to read there: the name must come back with it.
func TestARenameTakenBackGivesThePaperItsName(t *testing.T) {
	s, ctx, id, c := ingestedLibrary(t)
	const chatKey = "chat/019f.pdf"
	ingest(t, c, id, chatKey, "scan0001.pdf", paperAt)
	runPass(t, s, ctx, id)
	rename(t, s, ctx, id, chatKey, newKey)
	rename(t, s, ctx, id, newKey, chatKey)
	if doc, err := s.Document(ctx, id, idOf(t, id, chatKey)); err != nil || doc.FileName != "scan0001.pdf" {
		t.Fatalf("document = %+v, %v", doc, err)
	}
	if doc, due := onlyDue(t, s, ctx, id, both); !due || doc.SourceKey != chatKey || doc.Text == "" {
		t.Fatalf("due %v, %+v", due, doc)
	}
}

// The name of a paper just put in the trash is free, and its row still stands until the ingest's next pass.
func TestARenameTakesTheNameOfATrashedPaper(t *testing.T) {
	s, ctx, id, c := ingestedLibrary(t)
	ingest(t, c, id, newKey, "Fattura marzo.pdf", paperAt)
	rename(t, s, ctx, id, newKey, TrashPrefix+"r1/"+newKey)
	filledScan(t, s, ctx, id, c)
	rename(t, s, ctx, id, oldKey, newKey)
	doc, err := s.Document(ctx, id, idOf(t, id, newKey))
	if err != nil || len(doc.Values) != 1 {
		t.Fatalf("document = %+v, %v", doc, err)
	}
	if n := countWhere(t, c, "IndexedDocument"); n != 1 {
		t.Fatalf("%d rows, want the renamed paper's", n)
	}
}

// The ingest hears of the copy before the fields move: the row it wrote is the paper's.
func TestARenameKeepsTheRowTheIngestAlreadyWrote(t *testing.T) {
	s, ctx, id, c := ingestedLibrary(t)
	filledScan(t, s, ctx, id, c)
	ingest(t, c, id, newKey, "Fattura marzo.pdf", reindexedAt)
	rename(t, s, ctx, id, oldKey, newKey)
	doc, err := s.Document(ctx, id, idOf(t, id, newKey))
	if err != nil || len(doc.Values) != 1 || doc.IndexedAt != reindexedAt {
		t.Fatalf("document = %+v, %v", doc, err)
	}
	runPass(t, s, ctx, id)
	if doc, due := onlyDue(t, s, ctx, id, both); !due || doc.SourceKey != newKey {
		t.Fatalf("due %v, %+v; the row the ingest wrote was never filled", due, doc)
	}
}

// A rule, and the person's own page, read the paper and then make its record: a rename in between left a
// record on the old key, which a file loaded later under that name would have taken for its own.
func TestNothingIsWrittenOnTheKeyAPaperLeft(t *testing.T) {
	t.Run("by a rule", func(t *testing.T) {
		s, ctx, id, c := ingestedLibrary(t)
		saved(t, s, ctx, id, Label{Kind: KindType, Name: "Fattura", Algorithm: rules.Any, Pattern: "fattura", CaseInsensitive: true})
		ingest(t, c, id, oldKey, "scan0001.pdf", paperAt)
		read := readDocumentsDue
		t.Cleanup(func() { readDocumentsDue = read })
		readDocumentsDue = func(ctx context.Context, c *arcadedb.Client, limit int) ([]DocumentText, error) {
			docs, err := read(ctx, c, limit)
			return docs, errors.Join(err, s.Move(ctx, id, oldKey, newKey))
		}
		runPass(t, s, ctx, id)
		if f, held := recordOf(t, c, oldKey); held {
			t.Fatalf("the rule left %+v", f)
		}
	})
	t.Run("by the page", func(t *testing.T) {
		s, ctx, id, c := ingestedLibrary(t)
		for i := range 15 {
			ingest(t, c, id, oldKey, "scan0001.pdf", paperAt)
			wrote := make(chan error, 1)
			go func() {
				wrote <- s.ApplyToDocuments(ctx, id, []string{idOf(t, id, oldKey)},
					Diff{Set: []Value{{Field: FieldDocumentDate, ValueKey: "2026-04-14"}}, OwnPage: true})
			}()
			rename(t, s, ctx, id, oldKey, newKey)
			if err := <-wrote; err != nil && !errors.Is(err, ErrNotFound) {
				t.Fatal(err)
			}
			if f, held := recordOf(t, c, oldKey); held {
				t.Fatalf("round %d: the page left %+v", i, f)
			}
			if err := s.Remove(ctx, id, newKey); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func refsOf(vs []Value) []ValueRef {
	out := make([]ValueRef, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.ref())
	}
	return out
}
