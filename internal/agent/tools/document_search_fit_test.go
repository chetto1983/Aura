package tools

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
)

// rankedDocuments builds n documents, each one passage of passageBytes, best first.
func rankedDocuments(n, passageBytes int) []documents.RetrievalDocument {
	docs := make([]documents.RetrievalDocument, n)
	for i := range docs {
		id := fmt.Sprintf("doc_%d", i+1)
		docs[i] = documents.RetrievalDocument{
			DocumentID: id, Title: id + ".txt", Score: 1 - float64(i)/10,
			Passages: []documents.RetrievalPassage{{Text: strings.Repeat("x", passageBytes), CitationToken: "document:" + id + "@aa#chars=0-1"}},
		}
	}
	return docs
}

type fittedSearch struct {
	Documents []struct {
		DocumentID string `json:"document_id"`
	} `json:"documents"`
	Omitted []struct {
		DocumentID string  `json:"document_id"`
		Title      string  `json:"title"`
		Score      float64 `json:"score"`
	} `json:"omitted_documents"`
	DocumentFields map[string]docfields.FieldNames `json:"document_fields"`
}

func runFitted(t *testing.T, docs []documents.RetrievalDocument, args string, previewCap int) (ToolResult, fittedSearch) {
	t.Helper()
	fields := officeFilters()
	fields.named = map[string]docfields.FieldNames{}
	for _, doc := range docs {
		fields.named[doc.DocumentID] = docfields.FieldNames{Tags: []docfields.NamedValue{{Name: "interno"}}}
	}
	tool := &DocumentSearch{Library: &fakeLibrary{response: documents.RetrievalResponse{Documents: docs}}, Fields: fields}
	ctx := WithToolCallContext(t.Context(), "session", "toolcall", t.TempDir(), previewCap)
	result, err := tool.Execute(ctx, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	var out fittedSearch
	if !result.Truncated {
		body, _, _ := strings.Cut(result.Preview, "\n\n"+retainedFooterMarker)
		if err := json.Unmarshal([]byte(body), &out); err != nil {
			t.Fatalf("result is not JSON (%.200q): %v", result.Preview, err)
		}
	}
	return result, out
}

func ids(docs []struct {
	DocumentID string `json:"document_id"`
}) []string {
	out := make([]string, len(docs))
	for i, doc := range docs {
		out[i] = doc.DocumentID
	}
	return out
}

// Measured 2026-12-16 on the lab VM: 41 of 60 searches passed the 30,000-character cap, each cut
// mid-passage and paged back with read_tool_output. A search now keeps whole documents from the
// top and names the ones that did not fit.
func TestDocumentSearchFitsTheCap(t *testing.T) {
	t.Parallel()

	t.Run("the lowest-ranked documents move to omitted_documents", func(t *testing.T) {
		t.Parallel()
		result, out := runFitted(t, rankedDocuments(5, 3000), `{"query":"x","limit":5}`, 10000)
		if result.Truncated {
			t.Fatalf("a fitted search was still cut: %d bytes", result.Bytes)
		}
		kept := ids(out.Documents)
		if len(kept) == 0 || len(kept) == 5 || kept[0] != "doc_1" {
			t.Fatalf("kept %v", kept)
		}
		var omitted []string
		for _, doc := range out.Omitted {
			omitted = append(omitted, doc.DocumentID)
			if doc.Title != doc.DocumentID+".txt" || doc.Score <= 0 {
				t.Errorf("omitted entry lost its title or score: %+v", doc)
			}
			if _, ok := out.DocumentFields[doc.DocumentID]; ok {
				t.Errorf("document_fields still names omitted %s", doc.DocumentID)
			}
		}
		if !slices.Equal(append(kept, omitted...), []string{"doc_1", "doc_2", "doc_3", "doc_4", "doc_5"}) {
			t.Fatalf("kept %v then omitted %v, want rank order", kept, omitted)
		}
	})

	t.Run("a result that fits is untouched", func(t *testing.T) {
		t.Parallel()
		result, out := runFitted(t, rankedDocuments(3, 500), `{"query":"x"}`, 30000)
		if strings.Contains(result.Preview, "omitted_documents") || len(out.Documents) != 3 {
			t.Fatalf("documents %v, preview %.200q", ids(out.Documents), result.Preview)
		}
	})

	t.Run("one document over the cap on its own is still cut", func(t *testing.T) {
		t.Parallel()
		result, _ := runFitted(t, rankedDocuments(2, 12000), `{"query":"x"}`, 10000)
		if !result.Truncated || !strings.Contains(result.Preview, `"doc_1"`) || !strings.Contains(result.Preview, "omitted_documents") {
			t.Fatalf("truncated %v, preview head %.300q", result.Truncated, result.Preview)
		}
	})

	// Measured 2026-12-18: a search kept 26,088 characters at the median under the 30,000 cap, and
	// fifteen of them filled 226k of the window. A search now fits 12,000.
	t.Run("a search fits 12,000 characters under a 30,000 preview", func(t *testing.T) {
		t.Parallel()
		result, out := runFitted(t, rankedDocuments(5, 3600), `{"query":"x"}`, 30000)
		body, _, _ := strings.Cut(result.Preview, "\n\n"+retainedFooterMarker)
		if result.Truncated || len(body) > documentSearchResultCap {
			t.Fatalf("truncated %v, body %d characters", result.Truncated, len(body))
		}
		kept := ids(out.Documents)
		if len(kept) == 0 || len(kept) == 5 || kept[0] != "doc_1" {
			t.Fatalf("kept %v", kept)
		}
		var omitted []string
		for _, doc := range out.Omitted {
			omitted = append(omitted, doc.DocumentID)
		}
		if !slices.Equal(append(kept, omitted...), []string{"doc_1", "doc_2", "doc_3", "doc_4", "doc_5"}) {
			t.Fatalf("kept %v then omitted %v, want rank order", kept, omitted)
		}
	})

	t.Run("a top document over 12,000 is kept whole", func(t *testing.T) {
		t.Parallel()
		// Two 13,000-byte documents fit the 30,000 preview together but not 12,000.
		result, out := runFitted(t, rankedDocuments(2, 13000), `{"query":"x"}`, 30000)
		if result.Truncated || !slices.Equal(ids(out.Documents), []string{"doc_1"}) {
			t.Fatalf("truncated %v, kept %v", result.Truncated, ids(out.Documents))
		}
		if len(out.Omitted) != 1 || out.Omitted[0].DocumentID != "doc_2" {
			t.Fatalf("omitted %+v", out.Omitted)
		}
	})

	t.Run("a listing pages with next_offset and is never fitted", func(t *testing.T) {
		t.Parallel()
		result, _ := runFitted(t, nil, `{}`, 10000)
		if strings.Contains(result.Preview, "omitted_documents") {
			t.Fatalf("a listing carries omitted_documents: %.200q", result.Preview)
		}
	})
}

// Measured 2026-12-16: "counterparty":"Bank" failed the whole call with a Go decoding error.
func TestDocumentSearchTakesANameAsAList(t *testing.T) {
	t.Parallel()
	library := &fakeLibrary{}
	tool := &DocumentSearch{Library: library, Fields: officeFilters()}
	out := runFiltered(t, tool, `{"query":"fatture","type":"Fattura","counterparty":" acme SPA ","tags":"urgente"}`)
	got := library.request.Fields
	if got == nil || !slices.Equal(got.Types, []string{"l-fattura"}) || !slices.Equal(got.Counterparties, []string{"l-acme"}) ||
		!slices.Equal(got.Tags, []string{"l-urgente"}) {
		t.Fatalf("retrieval fields = %+v", got)
	}
	if len(out.Filters) != 3 {
		t.Fatalf("filters = %+v", out.Filters)
	}
	for _, raw := range []string{`{"query":"x","type":7}`, `{"query":"x","tags":{"a":1}}`, `{"query":"x","tags":[1]}`} {
		if _, err := tool.Execute(toolTestContext(t), json.RawMessage(raw)); err == nil {
			t.Errorf("args %s: accepted", raw)
		}
	}
}

func TestSearchFitCap(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ previewCap, want int }{
		{0, 0}, {-1, 0}, {30000, 12000}, {12000, 12000}, {8000, 8000},
	} {
		if got := searchFitCap(tc.previewCap); got != tc.want {
			t.Errorf("searchFitCap(%d) = %d, want %d", tc.previewCap, got, tc.want)
		}
	}
}
