//go:build arcadedb_integration

package docfields

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/arcadedb"
)

const paperAt = "2026-12-27 10:00:00.000"

func found(field, key string) Value {
	return Value{Field: field, ValueKey: key, SetBy: SetByClassifier, Evidence: "0.98"}
}

func foundType(name string) Value {
	v := Proposed(FieldType, name)
	v.SetBy, v.Evidence = SetByClassifier, "0.98"
	return v
}

func foundDate(iso string) Value {
	return Value{Field: FieldDocumentDate, ValueKey: iso, SetBy: SetByExtractor, Evidence: "Data: [" + iso + "]"}
}

// markFilled gives every indexed document the state the fill pass leaves: what "Da controllare" holds.
func markFilled(t *testing.T, c *arcadedb.Client) {
	t.Helper()
	if _, err := c.Command(context.Background(), "UPDATE IndexedDocument SET df_fill = 'filled', df_filled_at = indexed_at", nil); err != nil {
		t.Fatal(err)
	}
}

// both is an installation with the decision model and the chat model.
var both = Models{Decision: true, Chat: true}

func dueKeys(t *testing.T, s *Store, ctx context.Context, id string, there Models) []string {
	t.Helper()
	docs, err := s.FillDue(ctx, id, 10, there)
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(docs))
	for _, doc := range docs {
		keys = append(keys, doc.SourceKey)
	}
	return keys
}

// duePaper indexes one paper, runs the rules pass over it and returns it as the fill pass reads it.
func duePaper(t *testing.T, s *Store, ctx context.Context, id string, c *arcadedb.Client, key string) DocumentText {
	t.Helper()
	indexDocument(t, c, key, paperAt, "Fattura n. 7\nData: 14/04/2026")
	runPass(t, s, ctx, id)
	docs, err := s.FillDue(ctx, id, 10, both)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(docs, func(d DocumentText) bool { return d.SourceKey == key })
	if i < 0 {
		t.Fatalf("%s is not due after the rules pass", key)
	}
	return docs[i]
}

func fill(t *testing.T, s *Store, ctx context.Context, id string, doc DocumentText, values, guesses []Value) {
	t.Helper()
	if err := s.Fill(ctx, id, doc, Filling{Values: values, Guesses: guesses}); err != nil {
		t.Fatal(err)
	}
}

func recordOf(t *testing.T, c *arcadedb.Client, key string) (Fields, bool) {
	t.Helper()
	f, held, err := byKey(context.Background(), c, key)
	if err != nil {
		t.Fatal(err)
	}
	return f, held
}

func typeNames(t *testing.T, s *Store, ctx context.Context, id string) []string {
	t.Helper()
	labels, err := s.Labels(ctx, id, KindType)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, label := range labels {
		names = append(names, label.Name)
	}
	return names
}

// A value found is a value for the page, its filters and its counts, not yet confirmed; a guess
// lies beside it and is in none of them.
func TestFillPutsValuesInTheLibraryAndGuessesBesideThem(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	sure := duePaper(t, s, ctx, id, c, "chat/sure.pdf")
	unsure := duePaper(t, s, ctx, id, c, "chat/unsure.pdf")
	fill(t, s, ctx, id, sure, []Value{foundType("Fattura"), foundDate("2026-04-14")}, nil)
	fill(t, s, ctx, id, unsure, nil, []Value{foundType("Lettera"), foundDate("2026-02-10"), foundDate("2026-01-31"), foundDate("2021-03-01")})

	if got := typeNames(t, s, ctx, id); !slices.Equal(got, []string{"Fattura"}) {
		t.Fatalf("types = %v, want the one a paper took and not the guess", got)
	}
	f, _ := recordOf(t, c, "chat/sure.pdf")
	kind := f.value(FieldType)
	if strings.HasPrefix(kind.ValueKey, proposedPrefix) || kind.SetBy != SetByClassifier || kind.Accepted || kind.Evidence != "0.98" ||
		f.value(FieldDocumentDate).ValueKey != "2026-04-14" || f.value(FieldDocumentDate).SetBy != SetByExtractor || len(f.Guesses) != 0 {
		t.Fatalf("the sure paper = %+v", f)
	}
	filter := arcadedb.FieldFilter{Types: []string{kind.ValueKey}, DateFrom: "2026-04-01", DateTo: "2026-04-30", IncludeUnreviewed: true}
	listed, err := s.List(ctx, id, ListQuery{Fields: filter})
	if err != nil || !slices.Equal(keysOf(listed.Rows), []string{"chat/sure.pdf"}) || !listed.Rows[0].NeedsReview {
		t.Fatalf("the page's filters give %+v, %v", listed.Rows, err)
	}
	lists, err := s.LibraryLists(ctx, id)
	if err != nil || !slices.Equal(lists.Types, []ListedName{{Name: "Fattura", Documents: 1}}) {
		t.Fatalf("lists = %+v, %v", lists, err)
	}

	detail, err := s.Document(ctx, id, docID("chat/unsure.pdf"))
	if err != nil || len(detail.Values) != 0 || detail.NeedsReview || len(detail.Guesses) != 4 {
		t.Fatalf("the unsure paper = %+v, %v", detail, err)
	}
	if first := detail.Guesses[0]; first.ValueKey != "new:Lettera" || first.Display != "Lettera" || first.Evidence != "0.98" || first.SetAt.IsZero() ||
		detail.Guesses[1].ValueKey != "2026-02-10" || detail.Guesses[3].ValueKey != "2021-03-01" {
		t.Fatalf("guesses = %+v, want them as given, best first", detail.Guesses)
	}
	inbox, err := s.List(ctx, id, ListQuery{Inbox: true, Sort: "file_name"})
	if err != nil || !slices.Equal(keysOf(inbox.Rows), []string{"chat/sure.pdf", "chat/unsure.pdf"}) || len(inbox.Rows[1].Guesses) != 4 {
		t.Fatalf("to check = %+v, %v", inbox.Rows, err)
	}
	if due := dueKeys(t, s, ctx, id, both); len(due) != 0 {
		t.Fatalf("filled papers are due again: %v", due)
	}
}

func TestFillLeavesWhatThePersonTouched(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	_, contratto := officeLabels(t, s, ctx, id, c)
	kept := duePaper(t, s, ctx, id, c, "chat/kept.pdf")
	// The person sets the type and refuses a date while the model reads the paper.
	set := func(d Diff) {
		t.Helper()
		if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/kept.pdf")}, d); err != nil {
			t.Fatal(err)
		}
	}
	set(Diff{Set: []Value{{Field: FieldType, ValueKey: contratto.ID}, {Field: FieldDocumentDate, ValueKey: "2026-04-14"}}})
	set(Diff{Remove: []ValueRef{{Field: FieldDocumentDate, ValueKey: "2026-04-14"}}})
	fill(t, s, ctx, id, kept, []Value{foundType("Manuale"), foundDate("2026-04-14")},
		[]Value{foundType("Polizza"), foundDate("2026-04-14"), foundDate("2026-05-01")})

	f, _ := recordOf(t, c, "chat/kept.pdf")
	if f.value(FieldType).ValueKey != contratto.ID || f.value(FieldType).SetBy != SetByOperator || f.value(FieldDocumentDate).Field != "" {
		t.Fatalf("values = %+v, want the person's type and no date", f.Values)
	}
	if len(f.Guesses) != 1 || f.Guesses[0].ValueKey != "2026-05-01" {
		t.Fatalf("guesses = %+v, want the one date they did not refuse", f.Guesses)
	}
	if names := typeNames(t, s, ctx, id); slices.Contains(names, "Manuale") || slices.Contains(names, "Polizza") {
		t.Fatalf("types = %v: a value nobody took made a label", names)
	}

	confirmed := duePaper(t, s, ctx, id, c, "chat/confirmed.pdf")
	if err := s.ReviewDocuments(ctx, id, []string{docID("chat/confirmed.pdf")}); err != nil {
		t.Fatal(err)
	}
	fill(t, s, ctx, id, confirmed, []Value{foundType("Contratto")}, []Value{foundDate("2026-05-01")})
	f, _ = recordOf(t, c, "chat/confirmed.pdf")
	if f.ReviewedAt == nil || len(f.Guesses) != 0 || slices.ContainsFunc(f.Values, func(v Value) bool { return v.SetBy == SetByClassifier }) {
		t.Fatalf("a document confirmed while the model read it = %+v", f)
	}
}

// The person's save and the fill's write land in either order: theirs is what stays.
func TestFillAndThePersonAtOnce(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	_, contratto := officeLabels(t, s, ctx, id, c)
	for i := range 6 {
		key := fmt.Sprintf("chat/both-%d.pdf", i)
		doc := duePaper(t, s, ctx, id, c, key)
		errs := make(chan error, 2)
		go func() {
			errs <- s.Fill(ctx, id, doc, Filling{Values: []Value{foundType("Manuale"), foundDate("2026-04-14")}})
		}()
		go func() {
			errs <- s.ApplyToDocuments(ctx, id, []string{docID(key)}, Diff{Set: []Value{{Field: FieldType, ValueKey: contratto.ID}}})
		}()
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatal(err)
			}
		}
		f, _ := recordOf(t, c, key)
		if v := f.value(FieldType); v.ValueKey != contratto.ID || v.SetBy != SetByOperator || f.value(FieldDocumentDate).ValueKey != "2026-04-14" {
			t.Fatalf("%s = %+v, want the person's type and the paper's date", key, f.Values)
		}
	}
}

func TestFillIsDueOnceAfterTheRules(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	runPass(t, s, ctx, id)
	indexDocument(t, c, "chat/old.pdf", "2026-12-27 10:00:00.000", "Fattura")
	indexDocument(t, c, "chat/new.pdf", "2026-12-27 10:00:01.000", "Contratto")
	if due := dueKeys(t, s, ctx, id, both); len(due) != 0 {
		t.Fatalf("due before the rules pass: %v", due)
	}
	runPass(t, s, ctx, id)
	docs, err := s.FillDue(ctx, id, 1, both)
	if err != nil || len(docs) != 1 || docs[0].SourceKey != "chat/new.pdf" || docs[0].Text != "Contratto" {
		t.Fatalf("due = %+v, %v; want the newest paper with its text", docs, err)
	}
	fill(t, s, ctx, id, docs[0], nil, nil)
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, []string{"chat/old.pdf"}) {
		t.Fatalf("due after one paper with nothing found = %v", due)
	}
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET indexed_at = '2026-12-27 11:00:00.000' WHERE source_key = 'chat/new.pdf'", nil); err != nil {
		t.Fatal(err)
	}
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, []string{"chat/old.pdf"}) {
		t.Fatalf("a paper indexed again is due before the rules read it: %v", due)
	}
	runPass(t, s, ctx, id)
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, []string{"chat/new.pdf", "chat/old.pdf"}) {
		t.Fatalf("a paper indexed again = %v", due)
	}
	if err := s.ReviewDocuments(ctx, id, []string{docID("chat/new.pdf")}); err != nil {
		t.Fatal(err)
	}
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, []string{"chat/old.pdf"}) {
		t.Fatalf("a confirmed paper is due: %v", due)
	}
}

// A paper filled without the model waits for one: it is under "Da controllare" meanwhile, and once a
// model has read it, it is due no more.
func TestFillWithoutTheModelIsDueWhenThereIsOne(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	doc := duePaper(t, s, ctx, id, c, "chat/a.pdf")
	if err := s.Fill(ctx, id, doc, Filling{Values: []Value{foundDate("2026-04-14")}, Guesses: []Value{foundType("Fattura")}, Waits: Models{Decision: true}}); err != nil {
		t.Fatal(err)
	}
	if due := dueKeys(t, s, ctx, id, Models{}); len(due) != 0 {
		t.Fatalf("with no model still, due = %v", due)
	}
	if inbox := listedKeys(t, s, ctx, id, ListQuery{Inbox: true}); !slices.Equal(inbox, []string{"chat/a.pdf"}) {
		t.Fatalf("to check = %v", inbox)
	}
	if due := dueKeys(t, New(s.tenants), ctx, id, both); !slices.Equal(due, []string{"chat/a.pdf"}) {
		t.Fatalf("with a model again, after a restart, due = %v", due)
	}
	fill(t, s, ctx, id, doc, []Value{foundType("Fattura"), foundDate("2026-04-14")}, nil)
	f, _ := recordOf(t, c, "chat/a.pdf")
	if len(f.Values) != 2 || len(f.Guesses) != 0 {
		t.Fatalf("completed = %+v", f)
	}
	if due := dueKeys(t, s, ctx, id, both); len(due) != 0 {
		t.Fatalf("completed, and due again: %v", due)
	}
}

// What an older Aura had passed is "from before": neither filled by itself nor waiting to be checked.
func TestThePapersFromBeforeAreMarkedOnce(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	staleLibrary(t, c, 1100)
	indexDocument(t, c, "chat/arrived.pdf", paperAt, "Fattura")

	// The fill pass may be the first to look at the library.
	if due := dueKeys(t, s, ctx, id, both); len(due) != 0 {
		t.Fatalf("due before any rules pass: %v", due)
	}
	// The stale rows hold their mark as text, which the rules pass reads as another date.
	for runPass(t, s, ctx, id).Documents > 0 {
	}
	if n := countWhere(t, c, "IndexedDocument WHERE df_fill = 'before'"); n != 1100 {
		t.Fatalf("%d papers from before, want 1100", n)
	}
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, []string{"chat/arrived.pdf"}) {
		t.Fatalf("due = %v, want the new paper alone", due)
	}
	if inbox := listedKeys(t, s, ctx, id, ListQuery{Inbox: true}); len(inbox) != 0 {
		t.Fatalf("to check = %d papers, want none before one is filled", len(inbox))
	}

	// The mark outlives a change of the triggers, and a new process does not mark again.
	for _, statement := range []string{
		"DROP TRIGGER df_ext_document", "CREATE TRIGGER df_ext_document AFTER UPDATE ON TYPE IndexedDocument EXECUTE SQL 'SELECT 1'",
	} {
		if _, err := c.Command(ctx, statement, nil); err != nil {
			t.Fatal(err)
		}
	}
	restarted := New(s.tenants)
	runPass(t, restarted, ctx, id)
	if due := dueKeys(t, restarted, ctx, id, both); !slices.Equal(due, []string{"chat/arrived.pdf"}) {
		t.Fatalf("after a trigger change due = %v", due)
	}

	// An ingest that reads the whole library again does not fill it.
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET indexed_at = '2026-12-28 10:00:00.000' WHERE source_key = 'chat/stale-0001.pdf'", nil); err != nil {
		t.Fatal(err)
	}
	runPass(t, restarted, ctx, id)
	if due := dueKeys(t, restarted, ctx, id, both); slices.Contains(due, "chat/stale-0001.pdf") {
		t.Fatal("a paper from before is due because it was indexed again")
	}
}

// A restart in the middle of the marking leaves no stamp: the next pass goes on, before it reads a
// new paper.
func TestTheMarkingOfThePapersFromBeforeResumes(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	staleLibrary(t, c, 20)
	if _, err := c.Command(ctx, "UPDATE IndexedDocument SET df_fill = 'before' LIMIT 7", nil); err != nil {
		t.Fatal(err)
	}
	indexDocument(t, c, "chat/arrived.pdf", paperAt, "Fattura")
	runPass(t, s, ctx, id)
	if n := countWhere(t, c, "IndexedDocument WHERE df_fill = 'before'"); n != 20 {
		t.Fatalf("%d papers from before, want 20", n)
	}
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, []string{"chat/arrived.pdf"}) {
		t.Fatalf("due = %v", due)
	}
}

func TestANewLibraryHasNoPapersFromBefore(t *testing.T) {
	s, ctx := liveStore(t)
	if docs, err := s.FillDue(ctx, uuid.NewString(), 1, both); err != nil || len(docs) != 0 {
		t.Fatalf("a library nothing was indexed into: %v, %v", docs, err)
	}
	s, ctx, id, c := indexedLibrary(t)
	duePaper(t, s, ctx, id, c, "chat/first.pdf")
	if n := countWhere(t, c, "IndexedDocument WHERE df_fill IS NOT NULL"); n != 0 {
		t.Fatalf("%d of the first papers were marked", n)
	}
}

// The paper changes while the model reads it: what was found is of a paper that is no more.
func TestFillWritesNothingForAPaperThatChangedMeanwhile(t *testing.T) {
	values, guesses := []Value{foundType("Fattura")}, []Value{foundDate("2026-04-14")}
	for name, change := range map[string]func(*testing.T, *Store, context.Context, string, *arcadedb.Client){
		"deleted": func(t *testing.T, _ *Store, ctx context.Context, _ string, c *arcadedb.Client) {
			if _, err := c.Command(ctx, "DELETE FROM IndexedDocument WHERE source_key = 'chat/a.pdf'", nil); err != nil {
				t.Fatal(err)
			}
		},
		"indexed again": func(t *testing.T, _ *Store, ctx context.Context, _ string, c *arcadedb.Client) {
			if _, err := c.Command(ctx, "UPDATE IndexedDocument SET indexed_at = '2026-12-27 12:00:00.000' WHERE source_key = 'chat/a.pdf'", nil); err != nil {
				t.Fatal(err)
			}
		},
		"renamed": func(t *testing.T, s *Store, ctx context.Context, id string, _ *arcadedb.Client) {
			if err := s.Move(ctx, id, "chat/a.pdf", "chat/b.pdf"); err != nil {
				t.Fatal(err)
			}
		},
		"removed": func(t *testing.T, s *Store, ctx context.Context, id string, _ *arcadedb.Client) {
			if err := s.Remove(ctx, id, "chat/a.pdf"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, ctx, id, c := indexedLibrary(t)
			doc := duePaper(t, s, ctx, id, c, "chat/a.pdf")
			change(t, s, ctx, id, c)
			fill(t, s, ctx, id, doc, values, guesses)
			// A record left on the key would hand its values to a file loaded later under that name.
			if f, held := recordOf(t, c, "chat/a.pdf"); held {
				t.Fatalf("the old paper left %+v", f)
			}
			if names := typeNames(t, s, ctx, id); len(names) != 0 {
				t.Fatalf("it left the types %v", names)
			}
			if name != "indexed again" {
				if due := dueKeys(t, s, ctx, id, both); len(due) != 0 {
					t.Fatalf("due = %v, and its object is gone", due)
				}
			}
		})
	}
}

// A move that failed takes the record back: the paper is where it was, and still to fill or to check.
func TestAPaperMovedBackIsWhereItWas(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	doc := duePaper(t, s, ctx, id, c, "chat/a.pdf")
	back := func() {
		t.Helper()
		for _, keys := range [][2]string{{"chat/a.pdf", "x/a.pdf"}, {"x/a.pdf", "chat/a.pdf"}} {
			if err := s.Move(ctx, id, keys[0], keys[1]); err != nil {
				t.Fatal(err)
			}
		}
	}
	back()
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, []string{"chat/a.pdf"}) {
		t.Fatalf("moved back, due = %v", due)
	}
	fill(t, s, ctx, id, doc, []Value{foundType("Fattura")}, []Value{foundDate("2026-04-14")})
	back()
	f, _ := recordOf(t, c, "chat/a.pdf")
	if inbox := listedKeys(t, s, ctx, id, ListQuery{Inbox: true}); !slices.Equal(inbox, []string{"chat/a.pdf"}) || len(f.Values) != 1 || len(f.Guesses) != 1 {
		t.Fatalf("moved back, to check = %v, %+v", inbox, f)
	}
}

// A type the person removed does not come back by itself, nor one they renamed under its old name.
func TestATypeThePersonTookOffTheListStaysOff(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/1.pdf"), []Value{foundType("Fattura")}, nil)
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/2.pdf"), []Value{foundType("Polizza")}, nil)
	labels, err := s.Labels(ctx, id, KindType)
	if err != nil || len(labels) != 2 {
		t.Fatalf("labels = %+v, %v", labels, err)
	}
	fattura, polizza := labels[0], labels[1]
	// One is renamed and one deleted while the model reads a paper it takes for each.
	third, fourth := duePaper(t, s, ctx, id, c, "chat/3.pdf"), duePaper(t, s, ctx, id, c, "chat/4.pdf")
	fattura.Name = "FATTURA"
	if _, err := s.SaveLabel(ctx, id, fattura); err != nil {
		t.Fatal(err)
	}
	if _, left, err := s.FillTypes(ctx, id); err != nil || len(left) != 0 {
		t.Fatalf("another case left %v, %v", left, err)
	}
	fattura.Name = "Fatture ricevute"
	if _, err := s.SaveLabel(ctx, id, fattura); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteLabel(ctx, id, polizza.ID); err != nil {
		t.Fatal(err)
	}
	fill(t, s, ctx, id, third, []Value{foundType("Fattura")}, []Value{foundType("Polizza")})
	fill(t, s, ctx, id, fourth, []Value{found(FieldType, polizza.ID)}, []Value{foundType("Lettera")})

	types, left, err := New(s.tenants).FillTypes(ctx, id)
	slices.Sort(left)
	if err != nil || len(types) != 1 || types[0].Name != "Fatture ricevute" || !slices.Equal(left, []string{"fattura", "polizza"}) {
		t.Fatalf("types %+v, left %v, %v", types, left, err)
	}
	if f, _ := recordOf(t, c, "chat/3.pdf"); len(f.Values)+len(f.Guesses) != 0 {
		t.Fatalf("a type they renamed or removed came back: %+v", f)
	}
	if f, _ := recordOf(t, c, "chat/4.pdf"); len(f.Values) != 0 || len(f.Guesses) != 1 {
		t.Fatalf("a label deleted meanwhile was given: %+v", f)
	}
}

// A guess lives until its field has a value, whoever gives it, or the document is confirmed.
func TestAGuessGoesWhenItsFieldIsSettled(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	guesses := []Value{foundType("Lettera"), foundDate("2026-02-10"), foundDate("2026-01-31")}
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), nil, guesses)
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/b.pdf"), nil, guesses)

	if err := s.CopyRecord(ctx, id, "chat/a.pdf", "chat/copia.pdf"); err != nil {
		t.Fatal(err)
	}
	if f, _ := recordOf(t, c, "chat/copia.pdf"); len(f.Guesses) != 3 || f.Guesses[0].SetBy != SetByCopied {
		t.Fatalf("the copy = %+v", f)
	}
	if err := s.ApplyToDocuments(ctx, id, []string{docID("chat/a.pdf")}, Diff{Set: []Value{{Field: FieldType, ValueKey: "new:Lettera"}}}); err != nil {
		t.Fatal(err)
	}
	f, _ := recordOf(t, c, "chat/a.pdf")
	if got := typeNames(t, s, ctx, id); !slices.Equal(got, []string{"Lettera"}) || f.value(FieldType).SetBy != SetByOperator || len(f.Guesses) != 2 {
		t.Fatalf("a guess taken: types %v, %+v", got, f)
	}
	if err := s.ReviewDocuments(ctx, id, []string{docID("chat/a.pdf")}); err != nil {
		t.Fatal(err)
	}
	if f, _ := recordOf(t, c, "chat/a.pdf"); len(f.Guesses) != 0 {
		t.Fatalf("confirmed, and it still guesses %+v", f.Guesses)
	}
	b, _ := recordOf(t, c, "chat/b.pdf")
	if _, err := s.Suggest(ctx, id, b.RecordID, []Value{{Field: FieldDocumentDate, ValueKey: "2026-03-03", SetBy: "rule:lbl"}}); err != nil {
		t.Fatal(err)
	}
	if b, _ = recordOf(t, c, "chat/b.pdf"); len(b.Guesses) != 1 || b.Guesses[0].Field != FieldType {
		t.Fatalf("a rule gave the date, and it still guesses %+v", b.Guesses)
	}
}

// A guess names a label the person then deletes: tapped, it would set an id that names nothing.
func TestAGuessOfADeletedLabelIsNotShown(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	lettera, err := s.SaveLabel(ctx, id, Label{Kind: KindType, Name: "Lettera"})
	if err != nil {
		t.Fatal(err)
	}
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/a.pdf"), nil, []Value{found(FieldType, lettera.ID), foundDate("2026-02-10")})
	fill(t, s, ctx, id, duePaper(t, s, ctx, id, c, "chat/b.pdf"), nil, []Value{foundType("Polizza")})
	shown := func(key string) []string {
		t.Helper()
		detail, err := s.Document(ctx, id, docID(key))
		if err != nil {
			t.Fatal(err)
		}
		return guessKeys(Fields{Guesses: detail.Guesses})
	}
	if got := shown("chat/a.pdf"); !slices.Equal(got, []string{lettera.ID, "2026-02-10"}) {
		t.Fatalf("guesses = %v", got)
	}
	if err := s.DeleteLabel(ctx, id, lettera.ID); err != nil {
		t.Fatal(err)
	}
	if got := shown("chat/a.pdf"); !slices.Equal(got, []string{"2026-02-10"}) {
		t.Fatalf("after the label went: %v", got)
	}
	listed, err := s.List(ctx, id, ListQuery{Sort: "file_name"})
	if err != nil || len(listed.Rows[0].Guesses) != 1 || !slices.Equal(guessKeys(Fields{Guesses: listed.Rows[1].Guesses}), []string{"new:Polizza"}) {
		t.Fatalf("the list = %+v, %v", listed.Rows, err)
	}
}

// Two hundred pages are read for their beginning alone, whether a passage is long or short.
func TestFillDueReadsTheBeginningOfAPaper(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	fattura, _ := officeLabels(t, s, ctx, id, c)
	indexDocument(t, c, "chat/manuale.pdf", paperAt, "0000 Fattura")
	var rows []map[string]any
	for i := 1; i < 600; i++ {
		rows = append(rows, map[string]any{"passage_key": fmt.Sprintf("m#%d", i), "source_key": "chat/manuale.pdf", "ordinal": i,
			"text": fmt.Sprintf("%04d ", i) + strings.Repeat("è", 500)})
	}
	if _, err := c.Command(ctx, "INSERT INTO Passage CONTENT :rows", map[string]any{"rows": rows}); err != nil {
		t.Fatal(err)
	}
	runPass(t, s, ctx, id)
	docs, err := s.FillDue(ctx, id, 1, both)
	if err != nil || len(docs) != 1 {
		t.Fatalf("due = %d, %v", len(docs), err)
	}
	text := docs[0].Text
	if runes := len([]rune(text)); runes <= 4000 || len(text) > 40_000 || !strings.HasPrefix(text, "0000 Fattura\n0001 è") || !strings.Contains(text, "0007 è") {
		t.Fatalf("%d characters, %d bytes, starting %q", runes, len(text), text[:20])
	}
	if !slices.Equal(docs[0].Held, []string{FieldType}) {
		t.Fatalf("held = %v, want the type the rule %s gave", docs[0].Held, fattura.ID)
	}
}

func TestFillRefusesWhatIsNoFinding(t *testing.T) {
	s, ctx := liveStore(t)
	for name, v := range map[string]Value{
		"the person's":  {Field: FieldType, ValueKey: "x", SetBy: SetByOperator},
		"nobody's":      {Field: FieldType, ValueKey: "x"},
		"no date":       {Field: FieldDocumentDate, ValueKey: "2026-02-31", SetBy: SetByClassifier},
		"without a key": {Field: FieldType, SetBy: SetByClassifier},
	} {
		for _, lists := range [][2][]Value{{{v}, nil}, {nil, {v}}} {
			if err := s.Fill(ctx, uuid.NewString(), DocumentText{}, Filling{Values: lists[0], Guesses: lists[1]}); err == nil {
				t.Errorf("%s was accepted", name)
			}
		}
	}
}
