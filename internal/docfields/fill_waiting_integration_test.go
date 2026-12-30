//go:build arcadedb_integration

package docfields

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// deliveredBy says which object keys Aura delivered, per identity.
func deliveredBy(of map[string][]string) Delivered {
	return func(_ context.Context, identityID string) ([]string, error) { return of[identityID], nil }
}

// oldPaper indexes a paper an older Aura's rules pass had read.
func oldPaper(t *testing.T, c *arcadedb.Client, key, at, sha string) {
	t.Helper()
	indexDocument(t, c, key, at, "Fattura\nData: 14/04/2026")
	if _, err := c.Command(context.Background(), "UPDATE IndexedDocument SET df_passed_at = indexed_at, raw_sha256 = :sha WHERE source_key = :k",
		map[string]any{"k": key, "sha": sha}); err != nil {
		t.Fatal(err)
	}
}

func stateOf(t *testing.T, s *Store, ctx context.Context, id string) FillState {
	t.Helper()
	state, err := s.FillState(ctx, id, true)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func pressFillBefore(t *testing.T, s *Store, ctx context.Context, id string) {
	t.Helper()
	if err := s.FillBefore(ctx, id); err != nil {
		t.Fatal(err)
	}
}

func TestWhatIsNoPaperDoesNotWait(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	s.WithDelivered(deliveredBy(map[string][]string{id: {"chat/by-aura.pdf"}}))
	notPapers := []string{"chat/note.txt", "chat/todo.md", "chat/server.log", "chat/main.go", "media/holiday.jpg", "chat/clip.mp4", "chat/mail.eml", "chat/by-aura.pdf"}
	papers := []string{"chat/a.PDF", "chat/b.docx", "chat/c.xlsx", "chat/d.csv", "chat/e.pptx"}
	for _, key := range append(slices.Clone(notPapers), papers...) {
		indexDocument(t, c, key, paperAt, "Fattura")
	}
	runPass(t, s, ctx, id)

	due, err := s.FillDue(ctx, id, 50, both)
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{}
	for _, doc := range due {
		keys = append(keys, doc.SourceKey)
		fill(t, s, ctx, id, doc, []Value{foundDate("2026-04-14")}, nil)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, papers) {
		t.Fatalf("due = %v, want the papers alone", keys)
	}
	if n := countWhere(t, c, "IndexedDocument WHERE df_fill = 'skipped'"); n != len(notPapers) {
		t.Fatalf("%d skipped, want %d", n, len(notPapers))
	}
	inbox := listedKeys(t, s, ctx, id, ListQuery{Inbox: true, FileType: "all"})
	slices.Sort(inbox)
	if !slices.Equal(inbox, papers) {
		t.Fatalf("to check = %v", inbox)
	}
	if all := listedKeys(t, s, ctx, id, ListQuery{FileType: "all"}); len(all) != len(notPapers)+len(papers) {
		t.Fatalf("all = %v", all)
	}
	if state := stateOf(t, s, ctx, id); state.Waiting != len(papers) || state.Before != 0 {
		t.Fatalf("state = %+v", state)
	}

	if state, err := s.FillState(ctx, id, false); err != nil || state.Waiting != 0 {
		t.Fatalf("counted though not asked: %+v, %v", state, err)
	}
	if err := s.DismissCompanyLine(ctx, id); err != nil {
		t.Fatal(err)
	}
	if state := stateOf(t, s, ctx, id); state.Waiting != 0 || !state.CompanyLineDismissed {
		t.Fatalf("counted for a line that was dismissed: %+v", state)
	}

	// A note written again is still a note, and a new list does not make it a paper.
	indexedAgain(t, s, ctx, id, c, "chat/note.txt", "2026-12-28 10:00:00.000", "other-bytes")
	lookAgain(t, s, ctx, id, ChangedTypes, ChangedTags, ChangedProfile)
	if again := dueKeys(t, s, ctx, id, both); slices.ContainsFunc(again, func(k string) bool { return slices.Contains(notPapers, k) }) {
		t.Fatalf("due again = %v", again)
	}
	// The person's own load of the file Aura delivered has a key of its own: it is a paper.
	indexDocument(t, c, "uploads/u1/by-aura.pdf", paperAt, "Fattura")
	runPass(t, s, ctx, id)
	if again := dueKeys(t, s, ctx, id, both); !slices.Contains(again, "uploads/u1/by-aura.pdf") {
		t.Fatalf("the person's load is not due: %v", again)
	}
}

func TestWithoutKnowingWhatAuraDeliveredNothingIsFilled(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	s.WithDelivered(func(context.Context, string) ([]string, error) { return nil, errors.New("no database") })
	indexDocument(t, c, "chat/a.pdf", paperAt, "Fattura")
	runPass(t, s, ctx, id)
	if docs, err := s.FillDue(ctx, id, 1, both); err == nil || len(docs) != 0 {
		t.Fatalf("due = %v, %v", docs, err)
	}
	if _, err := s.FillState(ctx, id, true); err == nil {
		t.Fatal("the state was given without knowing which files are Aura's")
	}
	if n := countWhere(t, c, "IndexedDocument WHERE df_fill IS NOT NULL"); n != 0 {
		t.Fatalf("%d papers marked", n)
	}
}

func TestThePapersFromBeforeAreFilledOnThePersonsWord(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	s.WithDelivered(deliveredBy(map[string][]string{id: {"chat/by-aura.pdf"}}))
	oldPaper(t, c, "chat/old-1.pdf", "2026-10-01 10:00:00.000", "s1")
	oldPaper(t, c, "chat/old-2.pdf", "2026-10-02 10:00:00.000", "s2")
	oldPaper(t, c, "chat/note.txt", "2026-10-03 10:00:00.000", "s3")
	oldPaper(t, c, "chat/by-aura.pdf", "2026-10-04 10:00:00.000", "s4")

	if state := stateOf(t, s, ctx, id); state.Before != 2 || state.Waiting != 0 {
		t.Fatalf("state = %+v, want the two papers from before", state)
	}
	if due := dueKeys(t, s, ctx, id, both); len(due) != 0 {
		t.Fatalf("due before the person's word: %v", due)
	}

	// Pressed on two devices at once.
	done := make(chan error, 2)
	for range 2 {
		go func() { done <- s.FillBefore(ctx, id) }()
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	// The line goes at once, before anything is filled.
	if state := stateOf(t, s, ctx, id); state.Before != 0 || state.Waiting != 0 {
		t.Fatalf("after the press: %+v", state)
	}
	// A paper that arrives later still goes first, and a restart keeps the word.
	indexDocument(t, c, "chat/new.pdf", "2026-09-01 10:00:00.000", "Fattura")
	restarted := New(s.tenants).WithDelivered(s.delivered)
	runPass(t, restarted, ctx, id)
	want := []string{"chat/new.pdf", "chat/old-2.pdf", "chat/old-1.pdf"}
	if due := dueKeys(t, restarted, ctx, id, both); !slices.Equal(due, want) {
		t.Fatalf("due = %v, want %v", due, want)
	}

	docs, err := restarted.FillDue(ctx, id, 10, both)
	if err != nil {
		t.Fatal(err)
	}
	// Each still waits for the chat model, as after a first reading by the decision model.
	for _, doc := range docs {
		if err := restarted.Fill(ctx, id, doc, Filling{Values: []Value{foundDate("2026-04-14")}, Waits: Models{Chat: true}}); err != nil {
			t.Fatal(err)
		}
	}
	// Once read, they wait for their second reading as any other paper.
	want = []string{"chat/old-2.pdf", "chat/old-1.pdf", "chat/new.pdf"}
	if due := dueKeys(t, restarted, ctx, id, both); !slices.Equal(due, want) {
		t.Fatalf("second readings = %v, want %v", due, want)
	}
	if state := stateOf(t, restarted, ctx, id); state.Waiting != 3 {
		t.Fatalf("to check = %+v", state)
	}
}

func TestOldPapersDoNotHoldNewOnesBack(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	oldPaper(t, c, "chat/old.pdf", "2026-12-28 10:00:00.000", "s1")
	pressFillBefore(t, s, ctx, id)
	indexDocument(t, c, "chat/new.pdf", paperAt, "Fattura")
	runPass(t, s, ctx, id)
	docs, err := s.FillDue(ctx, id, 1, both)
	if err != nil || len(docs) != 1 || docs[0].SourceKey != "chat/new.pdf" {
		t.Fatalf("first due = %v, %v", docs, err)
	}
	if err := s.Fill(ctx, id, docs[0], Filling{Waits: Models{Chat: true}}); err != nil {
		t.Fatal(err)
	}
	// The new paper's chat reading comes before the old paper's first one.
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, []string{"chat/new.pdf", "chat/old.pdf"}) {
		t.Fatalf("due = %v", due)
	}
}

// New bytes under an old name are a new paper; the same bytes indexed again are not.
func TestAPaperFromBeforeThatIsReplacedIsANewPaper(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	oldPaper(t, c, "chat/same.pdf", "2026-10-01 10:00:00.000", "s1")
	oldPaper(t, c, "chat/replaced.pdf", "2026-10-01 10:00:00.000", "s2")
	if state := stateOf(t, s, ctx, id); state.Before != 2 {
		t.Fatalf("state = %+v", state)
	}
	indexedAgain(t, s, ctx, id, c, "chat/same.pdf", "2026-12-28 10:00:00.000", "s1")
	indexedAgain(t, s, ctx, id, c, "chat/replaced.pdf", "2026-12-28 11:00:00.000", "s9")
	docs, err := s.FillDue(ctx, id, 10, both)
	if err != nil || len(docs) != 1 || docs[0].SourceKey != "chat/replaced.pdf" || docs[0].Filled {
		t.Fatalf("due = %+v, %v; want the replaced one, unread", docs, err)
	}
	// It is a new paper: it does not wait behind the new ones' second readings, as those from before do.
	indexDocument(t, c, "chat/new.pdf", paperAt, "Fattura")
	runPass(t, s, ctx, id)
	fresh, err := s.FillDue(ctx, id, 10, both)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(fresh, func(d DocumentText) bool { return d.SourceKey == "chat/new.pdf" })
	if err := s.Fill(ctx, id, fresh[i], Filling{Waits: Models{Chat: true}}); err != nil {
		t.Fatal(err)
	}
	if due := dueKeys(t, s, ctx, id, both); !slices.Equal(due, []string{"chat/replaced.pdf", "chat/new.pdf"}) {
		t.Fatalf("due = %v", due)
	}
	fill(t, s, ctx, id, fresh[i], nil, nil)
	fill(t, s, ctx, id, docs[0], []Value{foundDate("2026-04-14")}, nil)
	if state := stateOf(t, s, ctx, id); state.Before != 1 || state.Waiting != 2 {
		t.Fatalf("after filling it: %+v", state)
	}
}

// A person's lines and words are theirs alone.
func TestEachPersonHasTheirOwnLines(t *testing.T) {
	s, ctx, a, ca := indexedLibrary(t)
	b := uuid.NewString()
	cb, err := s.tenants.For(ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	// Nothing was ever indexed for b.
	if state := stateOf(t, s, ctx, b); state != (FillState{}) {
		t.Fatalf("an empty library says %+v", state)
	}
	pressFillBefore(t, s, ctx, b)
	for _, ddl := range []string{"CREATE VERTEX TYPE Passage IF NOT EXISTS", "CREATE VERTEX TYPE IndexedDocument IF NOT EXISTS",
		"CREATE PROPERTY IndexedDocument.indexed_at IF NOT EXISTS DATETIME"} {
		if _, err := cb.Command(ctx, ddl, nil); err != nil {
			t.Fatal(err)
		}
	}
	oldPaper(t, ca, "chat/a.pdf", paperAt, "a")
	oldPaper(t, cb, "chat/b-1.pdf", paperAt, "b1")
	oldPaper(t, cb, "chat/b-2.pdf", paperAt, "b2")
	if err := s.DismissCompanyLine(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := s.DismissCompanyLine(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, s, ctx, a); got != (FillState{Before: 1, CompanyLineDismissed: true}) {
		t.Fatalf("a = %+v", got)
	}
	if got := stateOf(t, s, ctx, b); got != (FillState{Before: 2}) {
		t.Fatalf("b = %+v", got)
	}
	pressFillBefore(t, s, ctx, a)
	if got := stateOf(t, s, ctx, b); got.Before != 2 {
		t.Fatalf("b after a's press = %+v", got)
	}
	if due := dueKeys(t, s, ctx, b, both); len(due) != 0 {
		t.Fatalf("b's papers are due on a's word: %v", due)
	}
	if got := stateOf(t, New(s.tenants), ctx, a); !got.CompanyLineDismissed || got.Before != 0 {
		t.Fatalf("a after a restart = %+v", got)
	}
}

// The page that takes a file in asks its row whether Aura has read it: a paper the fill has not
// reached, one it has read and left empty, and what is no paper.
func TestARowSaysWhetherAuraHasReadIt(t *testing.T) {
	s, ctx, id, c := indexedLibrary(t)
	read := duePaper(t, s, ctx, id, c, "chat/read.pdf")
	fill(t, s, ctx, id, read, nil, nil)
	indexDocument(t, c, "chat/photo.jpg", paperAt, "")
	runPass(t, s, ctx, id)
	if _, err := s.FillDue(ctx, id, 10, both); err != nil {
		t.Fatal(err)
	}
	indexDocument(t, c, "chat/waiting.pdf", paperAt, "Fattura")

	want := map[string]string{"chat/read.pdf": "filled", "chat/photo.jpg": "skipped", "chat/waiting.pdf": ""}
	listed, err := s.List(ctx, id, ListQuery{FileType: "all"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, row := range listed.Rows {
		got[row.SourceKey] = row.Fill
	}
	if !maps.Equal(got, want) {
		t.Fatalf("list: %v, want %v", got, want)
	}
	for key, fill := range want {
		detail, err := s.Document(ctx, id, docID(key))
		if err != nil {
			t.Fatal(err)
		}
		if detail.Fill != fill {
			t.Errorf("%s: fill %q, want %q", key, detail.Fill, fill)
		}
	}
}
