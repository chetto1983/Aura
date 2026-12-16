package tools

import (
	"encoding/json"
	"fmt"
)

// omittedDocument names a document the search ranked but the result had no room for, so the
// model can read it with the same query and document_ids, and knows it did not see it.
type omittedDocument struct {
	DocumentID string  `json:"document_id"`
	Title      string  `json:"title"`
	Score      float64 `json:"score"`
}

// marshalFitted encodes the result, moving whole documents from the bottom of the ranking to
// omitted_documents until it fits previewCap (spec 2026-12-16-document-search-result-size,
// follow-up). Measured on the lab VM: 41 of 60 searches passed the 30,000-character cap and
// were cut mid-passage, then paged back with read_tool_output. A single document that does
// not fit on its own is left for the cap to cut, as before; previewCap 0 fits nothing.
func marshalFitted(result documentSearchResult, previewCap int) ([]byte, error) {
	out, err := json.Marshal(result)
	for err == nil && previewCap > 0 && len(out) > previewCap && len(result.Documents) > 1 {
		last := result.Documents[len(result.Documents)-1]
		result.Documents = result.Documents[:len(result.Documents)-1]
		result.Omitted = append([]omittedDocument{{DocumentID: last.DocumentID, Title: last.Title, Score: last.Score}}, result.Omitted...)
		delete(result.DocumentFields, last.DocumentID)
		out, err = json.Marshal(result)
	}
	if err != nil {
		return nil, fmt.Errorf("marshal results: %w", err)
	}
	return out, nil
}
