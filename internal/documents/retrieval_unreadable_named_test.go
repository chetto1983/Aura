package documents

import (
	"errors"
	"slices"
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
)

func lockedCard(id string) RetrievalCard {
	return RetrievalCard{DocumentID: id, Title: id + ".pdf", SourceKey: "chat/" + id + ".pdf",
		OriginalSHA256: id, Unreadable: "password"}
}

func documentIDs(docs []RetrievalDocument) []string {
	ids := make([]string, len(docs))
	for i, doc := range docs {
		ids[i] = doc.DocumentID
	}
	return ids
}

var errTestPassages = errors.New("the passage index is down")

// The files named that cannot be read follow the ranking and pass its limit, once each, whichever
// legs ran.
func TestRetrieveAppendsTheNamedFilesThatCannotBeRead(t *testing.T) {
	t.Parallel()
	ranked := retrievalCard()
	named := []RetrievalCard{ranked, lockedCard("doc_locked")}
	control := &fakeRetrievalControl{cards: []RetrievalCard{ranked}, named: named}
	for name, passages := range map[string]PassageIndex{
		"with passages":          &fakePassageIndex{},
		"no passage index":       nil,
		"a failed passage index": &fakePassageIndex{fusedErr: errTestPassages},
	} {
		response, err := (&HostRetriever{
			ControlPlane: control, PassageIndex: passages, Embedder: &fakeRetrievalEmbedder{vector: []float64{0.1, 0.2}},
		}).Retrieve(t.Context(), RetrievalRequest{IdentityID: retrievalIdentity, Query: "contratto notaio", Limit: 1})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := documentIDs(response.Documents); !slices.Equal(got, []string{ranked.DocumentID, "doc_locked"}) {
			t.Fatalf("%s: answered %v", name, got)
		}
		last := response.Documents[1]
		if !last.RequiresOpen || last.Unreadable != "password" || last.Score != 0 || last.Evidence[0].Leg != "name" {
			t.Fatalf("%s: %+v", name, last)
		}
	}
}

func TestRetrieveDoesNotAbstainWhenOnlyANamedFileAnswers(t *testing.T) {
	t.Parallel()
	response, err := (&HostRetriever{
		ControlPlane: &fakeRetrievalControl{named: []RetrievalCard{lockedCard("doc_locked")}},
		PassageIndex: &fakePassageIndex{fused: []arcadedb.PassageCandidate{}},
		Embedder:     &fakeRetrievalEmbedder{vector: []float64{0.1, 0.2}},
	}).Retrieve(t.Context(), RetrievalRequest{IdentityID: retrievalIdentity, Query: "contratto notaio"})
	if err != nil || response.Abstained || !slices.Equal(documentIDs(response.Documents), []string{"doc_locked"}) {
		t.Fatalf("response = %+v, %v", response, err)
	}
}
