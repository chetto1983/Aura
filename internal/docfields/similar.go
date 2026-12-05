package docfields

import (
	"context"
	"fmt"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// similarLimit is how many similar documents the detail shows.
const similarLimit = 8

// Similar is the documents most like one document, best first, and the evidence that ranked
// them: "dense" normally, "lexical" for a document that has no vector.
type Similar struct {
	Documents []DocumentRef `json:"documents"`
	Legs      string        `json:"legs"`
}

// Similar ranks the identity's other documents by likeness to documentID
// (arcadedb.SimilarDocuments, which measured why the dense leg is the one asked for). Its exact
// copies are left out: the detail lists them as duplicates.
func (s *Store) Similar(ctx context.Context, identityID, documentID string) (Similar, error) {
	c, err := s.client(ctx, identityID)
	if err != nil {
		return Similar{}, err
	}
	result, err := c.SimilarDocuments(ctx, documentID, similarLimit, arcadedb.SimilarDense)
	if err != nil {
		return Similar{}, err
	}
	out := Similar{Documents: []DocumentRef{}, Legs: string(result.Legs)}
	if len(result.DocumentIDs) == 0 {
		return out, nil
	}
	rows, err := c.Query(ctx, "SELECT search_document_id, file_name FROM IndexedDocument WHERE search_document_id IN :ids",
		map[string]any{"ids": result.DocumentIDs})
	if err != nil {
		return Similar{}, fmt.Errorf("read the similar documents' names: %w", err)
	}
	names := map[string]string{}
	for _, row := range rows {
		names[str(row["search_document_id"])] = str(row["file_name"])
	}
	for _, id := range result.DocumentIDs {
		if name, ok := names[id]; ok {
			out.Documents = append(out.Documents, DocumentRef{ID: id, FileName: name})
		}
	}
	return out, nil
}
