package tools

import (
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
)

func notedFilters(ids ...string) *fakeFieldFilters {
	fields := listingFilters()
	fields.noteMatched.Total = len(ids)
	for _, id := range ids {
		fields.noteMatched.Rows = append(fields.noteMatched.Rows, docfields.DocumentRow{ID: id})
	}
	return fields
}

func noteReport(t *testing.T, out filteredSearch) int {
	t.Helper()
	for _, report := range out.Filters {
		if report.Name == "note" {
			if !slices.Equal(report.Values, []string{"pagata"}) {
				t.Fatalf("note report values = %v", report.Values)
			}
			return report.AdmittedDocuments
		}
	}
	t.Fatalf("no note report in %+v", out.Filters)
	return 0
}

// "Quali documenti ho segnato come pagati?": with no query the note lists, through the cockpit's
// own note search.
func TestDocumentSearchNoteListsTheNotedDocuments(t *testing.T) {
	t.Parallel()
	library, fields := &fakeLibrary{}, notedFilters("doc_a", "doc_b")
	out := runFiltered(t, &DocumentSearch{Library: library, Fields: fields}, `{"note":" pagata "}`)
	if library.request.Query != "" {
		t.Fatal("a note listing went through the ranked search")
	}
	if q := fields.noteAsked; q == nil || q.Note != "pagata" || q.FileType != "all" || q.Limit != documents.DefaultMaxDocumentIDs {
		t.Fatalf("note match query = %+v", q)
	}
	if q := fields.listAsked; q == nil || q.Note != "pagata" || q.Sort != "-indexed_at" {
		t.Fatalf("listing query = %+v", q)
	}
	if got := noteReport(t, out); got != 2 {
		t.Fatalf("note admitted %d, want 2", got)
	}
	if len(out.Documents) != 2 || out.Abstained {
		t.Fatalf("listing = %+v", out.RetrievalResponse)
	}
}

// With a query, only the documents whose notes match are ranked, inside document_ids when given.
func TestDocumentSearchNoteNarrowsTheRetrieval(t *testing.T) {
	t.Parallel()
	library, fields := &fakeLibrary{}, notedFilters("doc_a", "doc_b", "doc_c")
	out := runFiltered(t, &DocumentSearch{Library: library, Fields: fields}, `{"query":"importo","note":"pagata"}`)
	if !slices.Equal(library.request.DocumentIDs, []string{"doc_a", "doc_b", "doc_c"}) {
		t.Fatalf("retrieval scope = %v", library.request.DocumentIDs)
	}
	if got := noteReport(t, out); got != 3 {
		t.Fatalf("note admitted %d, want 3", got)
	}

	library, fields = &fakeLibrary{}, notedFilters("doc_a", "doc_b", "doc_c")
	runFiltered(t, &DocumentSearch{Library: library, Fields: fields}, `{"query":"importo","note":"pagata","document_ids":["doc_c","doc_x","doc_a"]}`)
	if !slices.Equal(library.request.DocumentIDs, []string{"doc_c", "doc_a"}) {
		t.Fatalf("retrieval scope with document_ids = %v", library.request.DocumentIDs)
	}
}

// A note that matches nothing, or nothing inside document_ids, abstains: an empty scope would
// search the whole library instead.
func TestDocumentSearchNoteMatchingNothingAbstains(t *testing.T) {
	t.Parallel()
	for name, raw := range map[string]string{
		"no note matches":      `{"query":"importo","note":"pagata"}`,
		"none in document_ids": `{"query":"importo","note":"pagata","document_ids":["doc_x"]}`,
		"listing":              `{"note":"pagata"}`,
	} {
		t.Run(name, func(t *testing.T) {
			ids := []string{"doc_a"}
			if name != "none in document_ids" {
				ids = nil
			}
			library, fields := &fakeLibrary{}, notedFilters(ids...)
			out := runFiltered(t, &DocumentSearch{Library: library, Fields: fields}, raw)
			if library.request.Query != "" || fields.listAsked != nil {
				t.Fatal("a note matching nothing still searched")
			}
			if !out.Abstained || out.AbstentionReason != documents.AbstainedFilterAdmitsNothing {
				t.Fatalf("answer = %+v", out.RetrievalResponse)
			}
			if got := noteReport(t, out); got != len(ids) {
				t.Fatalf("note admitted %d, want %d", got, len(ids))
			}
		})
	}
}

// More notes match than a search can rank among: the tool says so rather than ranking a cut.
func TestDocumentSearchNoteRefusesAScopeTooWide(t *testing.T) {
	t.Parallel()
	fields := notedFilters("doc_a")
	fields.noteMatched.Total = documents.DefaultMaxDocumentIDs + 1
	_, err := (&DocumentSearch{Library: &fakeLibrary{}, Fields: fields}).Execute(toolTestContext(t), []byte(`{"query":"importo","note":"pagata"}`))
	if err == nil || !strings.Contains(err.Error(), "101 documents") {
		t.Fatalf("err = %v", err)
	}
	// Listing has no such bound: the list itself filters by the note.
	if _, err := (&DocumentSearch{Library: &fakeLibrary{}, Fields: notedFilters("doc_a")}).Execute(toolTestContext(t), []byte(`{"note":"pagata"}`)); err != nil {
		t.Fatal(err)
	}
}

func TestDocumentSearchNoteNeedsTheFieldStore(t *testing.T) {
	t.Parallel()
	_, err := (&DocumentSearch{Library: &fakeLibrary{}}).Execute(toolTestContext(t), []byte(`{"query":"importo","note":"pagata"}`))
	if err == nil || !strings.Contains(err.Error(), "note") {
		t.Fatalf("err = %v", err)
	}
}

// A note that matches, listed under a tag no noted document carries: the empty list is the
// filters', not an empty library's.
func TestDocumentSearchNoteListingNarrowedToNothingAbstains(t *testing.T) {
	t.Parallel()
	fields := notedFilters("doc_a")
	fields.listed = docfields.ListResult{}
	out := runFiltered(t, &DocumentSearch{Library: &fakeLibrary{}, Fields: fields}, `{"note":"pagata"}`)
	if !out.Abstained || out.AbstentionReason != documents.AbstainedFilterAdmitsNothing {
		t.Fatalf("answer = %+v", out.RetrievalResponse)
	}
}
