package tools

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/documents"
)

func searchJSON(t *testing.T, response documents.RetrievalResponse) (string, map[string]any) {
	t.Helper()
	tool := &DocumentSearch{Library: &fakeLibrary{response: response}}
	result, err := tool.Execute(toolTestContext(t), json.RawMessage(`{"query":"capitolato"}`))
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(result.Preview), &payload); err != nil {
		t.Fatalf("result is not JSON (%q): %v", result.Preview, err)
	}
	return result.Preview, payload
}

func assertKeys(t *testing.T, what string, object map[string]any, kept, dropped []string) {
	t.Helper()
	for _, key := range kept {
		if _, ok := object[key]; !ok {
			t.Errorf("%s lost %q: %v", what, key, object)
		}
	}
	for _, key := range dropped {
		if _, ok := object[key]; ok {
			t.Errorf("%s still carries %q, which another field repeats", what, key)
		}
	}
}

// Measured 2026-12-16 on the lab VM: 112 of 130 results passed the 30,000-character preview, and a
// third of each was a card restating the passage and per-passage fields restating citation_token.
func TestDocumentSearchShowsEachFactOnce(t *testing.T) {
	t.Parallel()
	start, end, score := 0, 40, 0.8
	evidence := []documents.RetrievalEvidence{{Leg: "dense", Rank: 1, Score: &score}}
	located := documents.PassageLocator{HeadingPath: []string{"Scope"}, CharStart: &start, CharEnd: &end}
	raw, payload := searchJSON(t, documents.RetrievalResponse{Documents: []documents.RetrievalDocument{{
		DocumentID: "doc_1", Title: "capitolato.pdf", Card: "Intro", OriginalSHA256: strings.Repeat("a", 64),
		Evidence: evidence,
		Passages: []documents.RetrievalPassage{{
			PassageID: "doc_1:0", Ordinal: 0, Text: "Il capitolato copre la fornitura.",
			CitationToken: "document:doc_1@aaaaaaaaaaaa#chars=0-40", CitationLocator: "chars=0-40",
			Locator: located, OriginalSHA256: strings.Repeat("a", 64), NormalizedSHA256: strings.Repeat("b", 64),
			Evidence: evidence,
			ContextAfter: []documents.PassageContext{{
				PassageID: "doc_1:1", Ordinal: 1, Text: "Segue la tabella.",
				CitationToken: "document:doc_1@aaaaaaaaaaaa#chars=40-80", Locator: located,
			}},
		}},
	}, {
		DocumentID: "doc_2", Title: "scansione.pdf", Card: "Only card", OriginalSHA256: strings.Repeat("c", 64),
		RequiresOpen: true, Evidence: evidence, Passages: []documents.RetrievalPassage{},
	}}})

	if strings.Count(raw, `"documents":`) != 1 {
		t.Fatalf("documents appears more than once: %s", raw)
	}
	docs, _ := payload["documents"].([]any)
	if len(docs) != 2 {
		t.Fatalf("documents = %v", payload["documents"])
	}
	withPassage, cardOnly := docs[0].(map[string]any), docs[1].(map[string]any)
	assertKeys(t, "a document with a passage", withPassage,
		[]string{"document_id", "title", "original_sha256", "evidence", "passages"}, []string{"card"})
	passage := withPassage["passages"].([]any)[0].(map[string]any)
	dropped := []string{"passage_id", "citation_locator", "original_sha256", "normalized_text_sha256"}
	assertKeys(t, "a passage", passage,
		[]string{"ordinal", "text", "citation_token", "locator", "evidence", "context_after"}, dropped)
	locator, _ := json.Marshal(passage["locator"])
	if string(locator) != `{"heading_path":["Scope"]}` {
		t.Errorf("passage locator = %s", locator)
	}
	neighbour := passage["context_after"].([]any)[0].(map[string]any)
	assertKeys(t, "a neighbour", neighbour, []string{"ordinal", "text", "citation_token", "locator"}, dropped)

	if cardOnly["card"] != "Only card" || cardOnly["requires_open"] != true || cardOnly["original_sha256"] == nil {
		t.Errorf("a document with no passage lost what it has: %v", cardOnly)
	}
}

func TestDocumentSearchOmitsEmptyLocator(t *testing.T) {
	t.Parallel()
	raw, _ := searchJSON(t, documents.RetrievalResponse{Documents: []documents.RetrievalDocument{{
		DocumentID: "doc_1", Passages: []documents.RetrievalPassage{{Text: "Riga.", CitationToken: "document:doc_1@aa#row=1"}},
	}}})
	if strings.Contains(raw, `"locator"`) {
		t.Errorf("a passage with no heading path carries a locator: %s", raw)
	}
}

// The agent is told why a file has no text and what helps, and not to open it: asked about a locked
// file it opened it, tried the PDF tools and the shell for 80 s, and never said what to do (lab VM,
// 2026-12-30).
func TestDocumentSearchSaysWhyAFileCannotBeRead(t *testing.T) {
	t.Parallel()
	docs := []documents.RetrievalDocument{}
	for _, reason := range []string{"password", "empty", "broken", "no_text", "too_long", "later", ""} {
		docs = append(docs, documents.RetrievalDocument{DocumentID: "d" + reason, Unreadable: reason,
			RequiresOpen: true, Evidence: []documents.RetrievalEvidence{}, Passages: []documents.RetrievalPassage{}})
	}
	_, payload := searchJSON(t, documents.RetrievalResponse{Documents: docs})
	said := []any{}
	for _, doc := range payload["documents"].([]any) {
		file := doc.(map[string]any)
		said = append(said, file["unreadable"])
		if toOpen := file["unreadable"] == nil; file["requires_open"] != toOpen {
			t.Errorf("%v: requires_open = %v, want %v", file["document_id"], file["requires_open"], toOpen)
		}
	}
	want := []any{
		"it has a password, so its text cannot be read; what helps: removing the password and loading the file again",
		"the file is empty; what helps: loading it again once it has its content",
		"the file is damaged and cannot be opened; what helps: loading a new copy of it",
		"no text was found in it; what helps: loading a clearer scan, or the file it was made from",
		"it is a scan of more than 20 pages, too long to be read; what helps: splitting it into parts of at most 20 pages and loading those",
		"it could not be read for now; what helps: nothing the operator has to do, Aura will try it again by herself",
		nil,
	}
	if !reflect.DeepEqual(said, want) {
		t.Fatalf("said %v, want %v", said, want)
	}
}

func TestTheDocumentToolsLeaveAFileThatCannotBeReadAlone(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct{ description, rule string }{
		"document_search": {(&DocumentSearch{}).Spec().Description, "do not open it and try no other tool on it, unless the operator then asks for it"},
		"document_open":   {(&DocumentOpen{}).Spec().Description, "Never use it on a hit that carries unreadable, unless the operator then asks for it"},
	} {
		if !strings.Contains(test.description, test.rule) {
			t.Errorf("%s does not say %q", name, test.rule)
		}
	}
}
