package documents

import (
	"testing"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// A locked file found by its name is answered with the reason, not as a file with nothing to say.
func TestARankedDocumentSaysWhyItCannotBeRead(t *testing.T) {
	t.Parallel()
	cards := retrievalCards([]arcadedb.DocumentCard{{
		SearchDocumentID: "doc_a", FileName: "chiusa.pdf", SourceKey: "chat/chiusa.pdf", Unreadable: "password",
	}})
	got := rankDocuments(cards, nil, exactLane{}, nil, 5, 3)
	if len(got) != 1 || got[0].Unreadable != "password" || !got[0].RequiresOpen {
		t.Fatalf("ranked %+v", got)
	}
}
