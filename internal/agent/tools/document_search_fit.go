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
	// Unreadable goes with the name: without it the file reads as one the search did not show.
	Unreadable string `json:"unreadable,omitempty"`
}

// marshalFitted encodes the result, moving whole documents from the bottom of the ranking to
// omitted_documents until it fits fitCap bytes (spec 2026-12-16-document-search-result-size,
// follow-up). Measured on the lab VM: 41 of 60 searches passed the 30,000-character cap and
// were cut mid-passage, then paged back with read_tool_output. A single document that does
// not fit on its own is kept whole, and only the preview cap cuts it; fitCap 0 fits nothing.
func marshalFitted(result documentSearchResult, fitCap int) ([]byte, error) {
	out, err := json.Marshal(result)
	for err == nil && fitCap > 0 && len(out) > fitCap && len(result.Documents) > 1 {
		last := result.Documents[len(result.Documents)-1]
		result.Documents = result.Documents[:len(result.Documents)-1]
		result.Omitted = append([]omittedDocument{{DocumentID: last.DocumentID, Title: last.Title, Score: last.Score, Unreadable: last.Unreadable}}, result.Omitted...)
		delete(result.DocumentFields, last.DocumentID)
		out, err = json.Marshal(result)
	}
	if err != nil {
		return nil, fmt.Errorf("marshal results: %w", err)
	}
	return out, nil
}

// documentSearchResultCap is the most a ranked search shows the model, in bytes like the preview
// cap, so accented text shows a little less. Chosen, not tuned. Measured 2026-12-18 on the
// lab VM: fitted to the 30,000-character preview cap a search kept 26,088 characters at the
// median, and the fifteen searches of one question filled 226k of a 400k window (prd.md §11).
const documentSearchResultCap = 12000

// searchFitCap is the size a ranked search fits to: the smaller of the call's preview cap and
// documentSearchResultCap. A call with no preview cap fits nothing, as before.
func searchFitCap(previewCap int) int {
	if previewCap <= 0 {
		return 0
	}
	return min(previewCap, documentSearchResultCap)
}
