//go:build arcadedb_integration

// A file that cannot be read has no text and no vector, so no ranked leg can return it: over a
// live ArcadeDB, asked through the call the agent makes, it is found by the words of its name.
//
// Run: ARCADEDB_URL=http://127.0.0.1:2480 ARCADEDB_PASSWORD=… go test -tags arcadedb_integration \
//
//	-run UnreadableByName ./internal/arcadedb/
package arcadedb_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/arcadedb"
	"github.com/chetto1983/aura/internal/identityctx"
)

const lockedSaid = "it has a password, so its text cannot be read; what helps: removing the password and loading the file again"

// goodPapers are readable documents on the query's vector, each with one passage of size runes.
func goodPapers(size int) []liveDocument {
	out := make([]liveDocument, 6)
	for i := range out {
		name := fmt.Sprintf("atto_%d.pdf", i+1)
		text := fmt.Sprintf("Atto %d: il notaio registra la compravendita. ", i+1) + strings.Repeat("parola ", size/7)
		out[i] = liveDocument{
			id: fmt.Sprintf("doc_atto%d", i+1), fileName: name, words: name + " atto pdf", card: name + " — PDF.",
			content:  name,
			passages: []livePassage{{text: text, vector: []float64{1, float64(i) / 20, 0}, space: liveSpace}},
		}
	}
	return out
}

// lockedPaper is a row as the ingest writes it for a file with a password: no card, no passage.
func lockedPaper(t *testing.T, client *arcadedb.Client, id, name, words string) {
	t.Helper()
	seedLibrary(t, client, liveSchema, []liveDocument{{id: id, fileName: name, words: words, content: name}})
	if _, err := client.Command(context.Background(),
		"UPDATE IndexedDocument SET unreadable = 'password', embedding = :zero WHERE search_document_id = :id",
		map[string]any{"zero": []float64{0, 0, 0}, "id": id}); err != nil {
		t.Fatal(err)
	}
}

type agentDocument struct {
	DocumentID string `json:"document_id"`
	Unreadable string `json:"unreadable"`
}

type agentAnswer struct {
	Abstained bool            `json:"abstained"`
	Documents []agentDocument `json:"documents"`
	Omitted   []agentDocument `json:"omitted_documents"`
}

func (a agentAnswer) ids() []string {
	out := make([]string, len(a.Documents))
	for i, doc := range a.Documents {
		out[i] = doc.DocumentID
	}
	return out
}

func askAsTheAgent(t *testing.T, client *arcadedb.Client, query string, limit int) agentAnswer {
	t.Helper()
	retriever, _ := liveRetriever(t, client)
	tool := &tools.DocumentSearch{Library: retriever}
	ctx := tools.WithToolCallContext(identityctx.WithIdentityID(context.Background(), liveIdentity),
		"session", "call", t.TempDir(), 1<<20)
	args, err := json.Marshal(map[string]any{"query": query, "limit": limit})
	if err != nil {
		t.Fatal(err)
	}
	result, err := tool.Execute(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	var out agentAnswer
	// A large result is followed by a line saying where the whole of it was kept.
	if err := json.NewDecoder(strings.NewReader(result.Preview)).Decode(&out); err != nil {
		t.Fatalf("result is not JSON (%q): %v", result.Preview, err)
	}
	return out
}

func TestUnreadableByNameIsAnsweredAfterTheGoodPapers(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	seedLibrary(t, client, liveSchema, goodPapers(0))
	const question = "cosa dice il contratto del notaio?"
	before := askAsTheAgent(t, client, question, 4)
	if len(before.Documents) != 4 {
		t.Fatalf("good papers = %v, want the limit", before.ids())
	}

	lockedPaper(t, client, "doc_locked", "contratto notaio.pdf", "contratto notaio.pdf contratto notaio pdf")
	// Shares one common word of the question with its name.
	lockedPaper(t, client, "doc_decoy", "cosa fare.pdf", "cosa fare.pdf cosa fare pdf")
	// Shares no word but its extension.
	lockedPaper(t, client, "doc_other", "estratto.pdf", "estratto.pdf estratto pdf")
	after := askAsTheAgent(t, client, question, 4)

	if got := after.ids(); !slices.Equal(got[:4], before.ids()) || !slices.Contains(got[4:], "doc_locked") ||
		slices.Contains(got, "doc_other") {
		t.Fatalf("answered %v after %v", got, before.ids())
	}
	for _, doc := range after.Documents[4:] {
		if doc.Unreadable != lockedSaid {
			t.Fatalf("%s says %q", doc.DocumentID, doc.Unreadable)
		}
	}
	// A question that does not name it, extension apart, does not bring it.
	if got := askAsTheAgent(t, client, "la compravendita in pdf", 4).ids(); slices.Contains(got, "doc_locked") {
		t.Fatalf("an unnamed locked file was answered: %v", got)
	}
}

func TestUnreadableByNameAloneIsNotAnAbstention(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	lockedPaper(t, client, "doc_locked", "contratto notaio.pdf", "contratto notaio.pdf contratto notaio pdf")
	got := askAsTheAgent(t, client, "cosa dice il contratto del notaio?", 5)
	if got.Abstained || !slices.Equal(got.ids(), []string{"doc_locked"}) || got.Documents[0].Unreadable != lockedSaid {
		t.Fatalf("answered %+v", got)
	}
}

// An accented name goes through the index as the ingest writes it (file_names.py, name_words).
func TestUnreadableByNameFindsAnAccentedWord(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	lockedPaper(t, client, "doc_city", "perché_città.pdf", "perché_città.pdf perché città pdf")
	for question, found := range map[string]bool{"cosa dice della città?": true, "CITTÀ": true, "cosa dice della cittadina?": false} {
		if got := askAsTheAgent(t, client, question, 5).ids(); slices.Contains(got, "doc_city") != found {
			t.Errorf("%q answered %v", question, got)
		}
	}
}

// An invoice's number names its file; a year names none beside a word.
func TestUnreadableByNameFindsANumber(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	lockedPaper(t, client, "doc_invoice", "FT_4471.pdf", "FT_4471.pdf FT 4471 pdf")
	lockedPaper(t, client, "doc_year", "bilancio 2026.pdf", "bilancio 2026.pdf bilancio 2026 pdf")
	got := askAsTheAgent(t, client, "Quanto è il totale della fattura 4471 del 2026?", 5).ids()
	if !slices.Equal(got, []string{"doc_invoice"}) {
		t.Fatalf("answered %v", got)
	}
}

// A result too long for the model drops documents from the bottom; the reason goes with the name.
func TestUnreadableByNameKeepsItsReasonWhenTheAnswerIsCut(t *testing.T) {
	client, _ := liveDocumentDatabase(t)
	seedLibrary(t, client, liveSchema, goodPapers(5000))
	lockedPaper(t, client, "doc_locked", "contratto notaio.pdf", "contratto notaio.pdf contratto notaio pdf")
	got := askAsTheAgent(t, client, "cosa dice il contratto del notaio?", 5)
	all := slices.Concat(got.Documents, got.Omitted)
	i := slices.IndexFunc(all, func(d agentDocument) bool { return d.DocumentID == "doc_locked" })
	if len(got.Omitted) == 0 || i < 0 || all[i].Unreadable != lockedSaid {
		t.Fatalf("answered %+v", got)
	}
}
