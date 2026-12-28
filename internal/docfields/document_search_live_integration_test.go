//go:build arcadedb_integration

package docfields_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
	"github.com/chetto1983/aura/internal/identityctx"
)

// A paper filled when it arrived is found by its type and its month with the arguments the model
// gives by default, and named as not confirmed yet; a guess is found by nothing.
func TestDocumentSearchFindsAFilledPaper(t *testing.T) {
	store, ctx, id, _ := docfields.OfficeLibrary(t)
	docfields.OfficePaper(t, store, id, "chat/d.pdf")
	if _, err := store.RunPass(ctx, id); err != nil {
		t.Fatal(err)
	}
	due, err := store.FillDue(ctx, id, 10, docfields.Models{Decision: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range due {
		if doc.SourceKey != "chat/d.pdf" {
			continue
		}
		letter, quote := docfields.Proposed(docfields.FieldType, "Lettera"), docfields.Proposed(docfields.FieldCounterparty, "Gialli")
		letter.SetBy, quote.SetBy = docfields.SetByClassifier, docfields.SetByClassifier
		date := docfields.Value{Field: docfields.FieldDocumentDate, ValueKey: "2026-04-14", SetBy: docfields.SetByExtractor}
		if err := store.Fill(ctx, id, doc, docfields.Filling{Values: []docfields.Value{letter, date}, Guesses: []docfields.Value{quote}}); err != nil {
			t.Fatal(err)
		}
	}
	tool := &tools.DocumentSearch{Library: &scopeEcho{}, Fields: store}
	call := tools.WithToolCallContext(identityctx.WithIdentityID(ctx, id), "session", "call", t.TempDir(), 1<<20)
	result, err := tool.Execute(call, json.RawMessage(`{"type":["lettera"],"date_from":"2026-04-01","date_to":"2026-04-30"}`))
	if err != nil {
		t.Fatal(err)
	}
	var out liveSearch
	if err := json.Unmarshal([]byte(result.Preview), &out); err != nil {
		t.Fatal(err)
	}
	c := docfields.DocID("chat/d.pdf")
	if fields := out.DocumentFields[c]; !slices.Equal(out.ids(), []string{c}) || fields.Type == nil ||
		*fields.Type != (docfields.NamedValue{Name: "Lettera"}) || fields.Counterparty != nil {
		t.Fatalf("found %v with %+v", out.ids(), fields)
	}
	if out.Lists == nil || !slices.Contains(out.Lists.Types, docfields.ListedName{Name: "Lettera", Documents: 1}) {
		t.Fatalf("library lists = %+v", out.Lists)
	}
}

// Who a paper is from is found the same way, by the name on the list however the paper writes it.
func TestDocumentSearchFindsAPaperByWhoItIsFrom(t *testing.T) {
	store, ctx, id, _ := docfields.OfficeLibrary(t)
	docfields.OfficePaper(t, store, id, "chat/d.pdf")
	if _, err := store.RunPass(ctx, id); err != nil {
		t.Fatal(err)
	}
	due, err := store.FillDue(ctx, id, 10, docfields.Models{Decision: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range due {
		sender := docfields.Proposed(docfields.FieldCounterparty, map[string]string{
			"chat/d.pdf": "Legnami Valdorsa S.r.l.", "chat/a.pdf": "LEGNAMI VALDORSA SRL"}[doc.SourceKey])
		if sender.Display == "" {
			continue
		}
		sender.SetBy = docfields.SetByClassifier
		if err := store.Fill(ctx, id, doc, docfields.Filling{Values: []docfields.Value{sender}}); err != nil {
			t.Fatal(err)
		}
	}
	tool := &tools.DocumentSearch{Library: &scopeEcho{}, Fields: store}
	call := tools.WithToolCallContext(identityctx.WithIdentityID(ctx, id), "session", "call", t.TempDir(), 1<<20)
	result, err := tool.Execute(call, json.RawMessage(`{"counterparty":["legnami valdorsa s.r.l."]}`))
	if err != nil {
		t.Fatal(err)
	}
	var out liveSearch
	if err := json.Unmarshal([]byte(result.Preview), &out); err != nil {
		t.Fatal(err)
	}
	a, c := docfields.DocID("chat/a.pdf"), docfields.DocID("chat/d.pdf")
	if got := out.ids(); !slices.Equal(slices.Sorted(slices.Values(got)), []string{a, c}) {
		t.Fatalf("found %v", got)
	}
	if from := out.DocumentFields[a].Counterparty; from == nil || *from != (docfields.NamedValue{Name: "Legnami Valdorsa S.r.l."}) {
		t.Fatalf("named as %+v, want the name on the list, not confirmed", from)
	}
}

// scopeEcho stands in for the ranked retrieval, which needs Postgres and the embedder: it returns
// the documents it was scoped to, so what document_search adds around it comes from the store.
type scopeEcho struct {
	asked []documents.RetrievalRequest
}

func (e *scopeEcho) Retrieve(_ context.Context, r documents.RetrievalRequest) (documents.RetrievalResponse, error) {
	e.asked = append(e.asked, r)
	out := documents.RetrievalResponse{Query: r.Query, Documents: []documents.RetrievalDocument{}}
	for _, id := range r.DocumentIDs {
		out.Documents = append(out.Documents, documents.RetrievalDocument{DocumentID: id})
	}
	return out, nil
}

type liveSearch struct {
	documents.RetrievalResponse
	Filters []struct {
		Name         string              `json:"name"`
		Admitted     int                 `json:"admitted_documents"`
		UnknownNames map[string][]string `json:"unknown_names"`
	} `json:"filters"`
	Lists          *docfields.LibraryLists         `json:"library_lists"`
	DocumentFields map[string]docfields.FieldNames `json:"document_fields"`
}

func (s liveSearch) admitted(t *testing.T, filter string) int {
	t.Helper()
	for _, f := range s.Filters {
		if f.Name == filter {
			return f.Admitted
		}
	}
	t.Fatalf("no %s filter report in %+v", filter, s.Filters)
	return 0
}

func (s liveSearch) ids() []string {
	out := make([]string, 0, len(s.Documents))
	for _, d := range s.Documents {
		out = append(out, d.DocumentID)
	}
	return out
}

// document_search on the real docfields.Store (spec 2026-12-05-docfields-fake-contract, decision
// 4): the names the model gives resolve against the operator's lists, the filters and the note
// search admit what ArcadeDB holds, and each document comes back with its fields and notes.
func TestDocumentSearchOnTheRealFieldsStore(t *testing.T) {
	store, ctx, id, _ := docfields.OfficeLibrary(t)
	a, b := docfields.DocID("chat/a.pdf"), docfields.DocID("chat/b.xlsx")
	if _, err := store.AddNote(ctx, id, a, "Pagata il 3/12 con bonifico"); err != nil {
		t.Fatal(err)
	}
	library := &scopeEcho{}
	tool := &tools.DocumentSearch{Library: library, Fields: store}
	search := func(t *testing.T, raw string) liveSearch {
		t.Helper()
		call := tools.WithToolCallContext(identityctx.WithIdentityID(ctx, id), "session", "call", t.TempDir(), 1<<20)
		result, err := tool.Execute(call, json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		var out liveSearch
		if err := json.Unmarshal([]byte(result.Preview), &out); err != nil {
			t.Fatalf("result is not JSON (%q): %v", result.Preview, err)
		}
		return out
	}

	t.Run("aTypeNameListsItsDocumentsWithTheirFields", func(t *testing.T) {
		out := search(t, `{"type":["fattura"]}`)
		if got := out.ids(); !slices.Equal(got, []string{b, a}) || out.admitted(t, "type") != 2 {
			t.Fatalf("listed %v, type admitted %d; want b then a, 2", got, out.admitted(t, "type"))
		}
		noted := out.DocumentFields[a]
		if noted.Type == nil || noted.Type.Name != "Fattura" || noted.NotesTotal != 1 || noted.Notes[0].Text != "Pagata il 3/12 con bonifico" {
			t.Fatalf("a's fields = %+v", noted)
		}
		if out.Lists == nil || !slices.ContainsFunc(out.Lists.Types, func(n docfields.ListedName) bool { return n.Name == "Fattura" }) {
			t.Fatalf("library lists = %+v", out.Lists)
		}
	})
	t.Run("aNameOnNoListAbstains", func(t *testing.T) {
		out := search(t, `{"type":["Ricevuta"]}`)
		if !out.Abstained || out.AbstentionReason != documents.AbstainedFilterAdmitsNothing || len(out.Filters[0].UnknownNames) == 0 {
			t.Fatalf("an unknown type = %+v, filters %+v", out.RetrievalResponse, out.Filters)
		}
	})
	t.Run("theNoteListsTheNotedDocument", func(t *testing.T) {
		out := search(t, `{"note":"pagata"}`)
		if got := out.ids(); !slices.Equal(got, []string{a}) || out.admitted(t, "note") != 1 {
			t.Fatalf("note listing %v, admitted %d", got, out.admitted(t, "note"))
		}
	})
	t.Run("theNoteScopesTheRanking", func(t *testing.T) {
		before := len(library.asked)
		out := search(t, `{"query":"importo","note":"bonifico"}`)
		if len(library.asked) != before+1 || !slices.Equal(library.asked[before].DocumentIDs, []string{a}) {
			t.Fatalf("retrieval requests %+v, want one scoped to a", library.asked[before:])
		}
		if out.DocumentFields[a].NotesTotal != 1 {
			t.Fatalf("ranked a's fields = %+v", out.DocumentFields[a])
		}
	})
	t.Run("aNoteMatchingNothingNeverRanks", func(t *testing.T) {
		before := len(library.asked)
		out := search(t, `{"query":"importo","note":"annullata"}`)
		if len(library.asked) != before || !out.Abstained || out.admitted(t, "note") != 0 {
			t.Fatalf("a note matching nothing: %d retrievals, %+v", len(library.asked)-before, out.RetrievalResponse)
		}
	})
}
