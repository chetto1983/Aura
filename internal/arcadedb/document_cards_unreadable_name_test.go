package arcadedb

import (
	"slices"
	"strings"
	"testing"
)

func TestUnreadableByNameKeepsOnlySharedWordsOfTheName(t *testing.T) {
	t.Parallel()
	row := func(id, name string) map[string]any {
		found := documentCardFixture(id, name, "")
		found["unreadable"] = "password"
		return found
	}
	index, requests := testDocumentIndex(t, func(recordedRequest) testResponse {
		return testResponse{Body: resultBody([]any{
			row("doc_ext", "estratto.pdf"), row("doc_a", "contratto_notaio.pdf"), row("doc_b", "Notaio 2.pdf"),
			row("doc_c", "contratto.docx"), row("doc_d", "contratto bis.pdf"),
		})}
	})
	filter := CandidateFilter{IdentityID: documentTestIdentity, Limit: 3, DocumentIDs: []string{"doc_a"}}
	cards, err := index.UnreadableByName(t.Context(), filter, "il contratto del notaio, il pdf?")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, card := range cards {
		if card.Score != 0 {
			t.Fatalf("%s carries a score", card.SearchDocumentID)
		}
		got = append(got, card.SearchDocumentID)
	}
	if !slices.Equal(got, []string{"doc_a", "doc_b", "doc_c"}) {
		t.Fatalf("named %v", got)
	}
	statement, _ := (*requests)[0].Payload["command"].(string)
	for _, want := range []string{"file_name_words", "ifnull(unreadable, '') <> ''", "search_document_id IN"} {
		if !strings.Contains(statement, want) {
			t.Fatalf("statement lacks %q:\n%s", want, statement)
		}
	}
	// A number names a file only when it is all that was asked: doc_b is "Notaio 2.pdf".
	for question, want := range map[string]int{"quanto abbiamo speso nel 2": 0, "il 2": 1} {
		if cards, err := index.UnreadableByName(t.Context(), filter, question); err != nil || len(cards) != want {
			t.Fatalf("%q names %d files, %v; want %d", question, len(cards), err, want)
		}
	}
	*requests = (*requests)[:1]
	// Nothing left to search for is no request.
	if cards, err := index.UnreadableByName(t.Context(), filter, "che il di?!"); err != nil || len(cards) != 0 {
		t.Fatalf("%v, %v", cards, err)
	}
	if len(*requests) != 1 {
		t.Fatalf("requests = %d", len(*requests))
	}
}
