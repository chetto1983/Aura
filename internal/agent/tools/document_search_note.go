package tools

import (
	"context"
	"fmt"
	"slices"

	"github.com/chetto1983/aura/internal/docfields"
	"github.com/chetto1983/aura/internal/documents"
)

// noteFilter searches the operator's notes alone, as the cockpit's note search does: a plain
// search never matches a note (spec A3). It reports, like a field filter, how many documents the
// note admits across the library. With a query it also returns the scope the retrieval ranks in:
// the noted documents, inside document_ids when those are given. A listing needs no scope: the
// list filters by the note itself.
func (t *DocumentSearch) noteFilter(ctx context.Context, owner string, args documentSearchArgs) (documentFilterReport, []string, error) {
	if t.Fields == nil {
		return documentFilterReport{}, nil, fmt.Errorf("document fields are not configured, so note cannot filter")
	}
	matched, err := t.Fields.List(ctx, owner, docfields.ListQuery{
		FileType: "all", Note: args.Note, Sort: "-indexed_at", Limit: documents.DefaultMaxDocumentIDs, Counts: docfields.CountTotal,
	})
	if err != nil {
		return documentFilterReport{}, nil, err
	}
	report := documentFilterReport{Name: "note", Values: []string{args.Note}, AdmittedDocuments: matched.Total}
	if args.Query == "" || matched.Total == 0 {
		return report, nil, nil
	}
	if matched.Total > len(matched.Rows) {
		return documentFilterReport{}, nil, fmt.Errorf(
			"note matches %d documents, more than the %d a search ranks among: quote a narrower phrase, or omit query to list them",
			matched.Total, documents.DefaultMaxDocumentIDs)
	}
	scope := make([]string, 0, len(matched.Rows))
	for _, row := range matched.Rows {
		scope = append(scope, row.ID)
	}
	if len(args.DocumentIDs) > 0 {
		scope = slices.DeleteFunc(slices.Clone(args.DocumentIDs), func(id string) bool { return !slices.Contains(scope, id) })
	}
	return report, scope, nil
}
