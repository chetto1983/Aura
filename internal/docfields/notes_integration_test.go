//go:build arcadedb_integration

package docfields

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestANoteIsSearchableOnlyThroughTheNoteFilter(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	for _, q := range []string{"CREATE PROPERTY Passage.text STRING", "CREATE INDEX ON Passage (text) FULL_TEXT"} {
		if _, err := c.Command(ctx, q, nil); err != nil {
			t.Fatal(err)
		}
	}
	indexDocument(t, c, "chat/fattura.pdf", "2026-12-05 10:00:00.000", "Fattura del fornitore")
	indexDocument(t, c, "chat/contratto.pdf", "2026-12-05 11:00:00.000", "Contratto")
	note, err := s.AddNote(ctx, id, docID("chat/fattura.pdf"), "  Richiamare Zanetti per lo sconto  ")
	if err != nil {
		t.Fatal(err)
	}
	if note.Text != "Richiamare Zanetti per lo sconto" || note.Author != SetByOperator || note.ID == "" {
		t.Fatalf("note = %+v", note)
	}
	list := func(q ListQuery) []string {
		t.Helper()
		r, err := s.List(ctx, id, q)
		if err != nil {
			t.Fatal(err)
		}
		return keysOf(r.Rows)
	}
	if got := list(ListQuery{Note: "Zanetti"}); !slices.Equal(got, []string{"chat/fattura.pdf"}) {
		t.Fatalf("note filter = %v, want the noted document", got)
	}
	for _, mode := range []string{"name", "content"} {
		if got := list(ListQuery{Search: "Zanetti", SearchMode: mode}); len(got) != 0 {
			t.Fatalf("a %s search matched the note: %v", mode, got)
		}
	}
	detail, err := s.Document(ctx, id, docID("chat/fattura.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if last := detail.History[len(detail.History)-1]; last.Field != FieldNote || last.Action != ActionSet || last.ValueKey != note.Text {
		t.Fatalf("history ends with %+v, want the note set", last)
	}
	if err := s.DeleteNote(ctx, id, docID("chat/fattura.pdf"), note.ID); err != nil {
		t.Fatal(err)
	}
	if got := list(ListQuery{Note: "Zanetti"}); len(got) != 0 {
		t.Fatalf("a deleted note still matches: %v", got)
	}
	notes, err := s.Notes(ctx, id, docID("chat/fattura.pdf"))
	if err != nil || len(notes) != 0 {
		t.Fatalf("notes after delete = %+v, %v", notes, err)
	}
	history, err := s.History(ctx, id, detail.RecordID)
	if err != nil || history[len(history)-1].Action != ActionRemoved || history[len(history)-1].ValueKey != note.Text {
		t.Fatalf("history after delete = %+v, %v", history, err)
	}
}

func TestNotesAreNewestFirstAndRefuseWhatIsNotTheirs(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	indexDocument(t, c, "chat/a.pdf", "2026-12-05 10:00:00.000", "uno")
	indexDocument(t, c, "chat/b.pdf", "2026-12-05 10:00:00.000", "due")
	first, err := s.AddNote(ctx, id, docID("chat/a.pdf"), "prima")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddNote(ctx, id, docID("chat/a.pdf"), "seconda"); err != nil {
		t.Fatal(err)
	}
	notes, err := s.Notes(ctx, id, docID("chat/a.pdf"))
	if err != nil || len(notes) != 2 || notes[0].Text != "seconda" || notes[1].Text != "prima" {
		t.Fatalf("notes = %+v, %v, want newest first", notes, err)
	}
	for _, text := range []string{"", "  \n "} {
		if _, err := s.AddNote(ctx, id, docID("chat/a.pdf"), text); !errors.Is(err, ErrInvalid) {
			t.Fatalf("blank note %q: %v, want ErrInvalid", text, err)
		}
	}
	if err := s.DeleteNote(ctx, id, docID("chat/b.pdf"), first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleting a's note through b: %v, want ErrNotFound", err)
	}
	if _, err := s.AddNote(ctx, uuid.NewString(), docID("chat/a.pdf"), "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another identity's document: %v, want ErrNotFound", err)
	}
}

func TestRemovingADocumentRemovesItsNotesAndEvents(t *testing.T) {
	s, ctx, id, cl := indexedLibrary(t)
	indexDocument(t, cl, "chat/gone.pdf", "2026-12-05 10:00:00.000", "via")
	if _, err := s.AddNote(ctx, id, docID("chat/gone.pdf"), "da buttare"); err != nil {
		t.Fatal(err)
	}
	held, err := s.Record(ctx, id, "chat/gone.pdf")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyDiff(ctx, id, []string{held.RecordID}, Diff{Set: []Value{{Field: FieldType, ValueKey: "lbl-fattura"}}}, SetByOperator); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, id, "chat/gone.pdf"); err != nil {
		t.Fatal(err)
	}
	for _, typ := range []string{"DocumentNote", "DocumentFieldEvent", "DocumentFields"} {
		rows, err := cl.Query(ctx, "SELECT count(*) AS n FROM "+typ+" WHERE record_id = :r", map[string]any{"r": held.RecordID})
		if err != nil || rows[0]["n"] != float64(0) {
			t.Fatalf("%s rows of the removed record: %v, %v", typ, rows, err)
		}
	}
}

// The agent reads a document's notes with its fields (plan 2026-12-05 Task 1): the newest five,
// each cut at 600 characters, with how many there are, and reading them writes no record.
func TestDocumentFieldsCarryTheNewestNotes(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	indexDocument(t, c, "chat/noted.pdf", "2026-12-05 10:00:00.000", "uno")
	indexDocument(t, c, "chat/bare.pdf", "2026-12-05 10:00:00.000", "due")
	at := time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { at = at.Add(time.Minute); return at }
	long := strings.Repeat("è", 700)
	added := map[string]Note{}
	for _, text := range []string{"n1", "n2", "n3", "n4", "n5", "n6", long} {
		note, err := s.AddNote(ctx, id, docID("chat/noted.pdf"), text)
		if err != nil {
			t.Fatal(err)
		}
		added[text] = note
	}
	countRecords := func() float64 {
		t.Helper()
		rows, err := c.Query(ctx, "SELECT count(*) AS n FROM DocumentFields", nil)
		if err != nil {
			t.Fatal(err)
		}
		return rows[0]["n"].(float64)
	}
	before := countRecords()
	named, err := s.DocumentFields(ctx, id, []string{docID("chat/noted.pdf"), docID("chat/bare.pdf")})
	if err != nil {
		t.Fatal(err)
	}
	noted := named[docID("chat/noted.pdf")]
	texts := make([]string, 0, len(noted.Notes))
	for _, n := range noted.Notes {
		texts = append(texts, n.Text)
	}
	want := []string{strings.Repeat("è", 600) + "…", "n6", "n5", "n4", "n3"}
	if !slices.Equal(texts, want) || !noted.Notes[0].Truncated || noted.Notes[1].Truncated || noted.NotesTotal != 7 {
		t.Fatalf("notes = %+v, total %d; want the newest five, the long one cut, total 7", noted.Notes, noted.NotesTotal)
	}
	if !noted.Notes[1].At.Equal(added["n6"].At) {
		t.Fatalf("second note at %s, want n6's %s", noted.Notes[1].At, added["n6"].At)
	}
	if bare := named[docID("chat/bare.pdf")]; bare.Notes != nil || bare.NotesTotal != 0 {
		t.Fatalf("a document with no notes = %+v", bare)
	}
	if after := countRecords(); after != before {
		t.Fatalf("reading the notes wrote records: %v before, %v after", before, after)
	}
}
