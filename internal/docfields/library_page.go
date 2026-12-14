package docfields

import (
	"context"
	"fmt"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// CountMode is how much of a result a list counts. The zero value is CountFacets.
type CountMode string

// The four modes, as the counts parameter names them; "facets" also names CountFacets.
const (
	CountFacets CountMode = ""      // rows, total and facets
	CountTotal  CountMode = "total" // rows and total
	CountOnly   CountMode = "only"  // the total, no rows
	CountNone   CountMode = "none"  // rows alone; Total stays zero and means nothing
)

const (
	defaultPageSize = 50
	maxPageSize     = 200
)

// parseCountMode reads the counts parameter. "facets" and an empty value are the default, so a
// page that does not know the parameter keeps its counts.
func parseCountMode(raw string) (CountMode, error) {
	switch mode := CountMode(raw); mode {
	case CountFacets, "facets":
		return CountFacets, nil
	case CountTotal, CountOnly, CountNone:
		return mode, nil
	}
	return "", invalid("unknown counts %q", raw)
}

// List reads a page of the library and counts as much of the whole result as q.Counts asks, so a
// view counts a filter once and then pages through it reading rows alone.
func (s *Store) List(ctx context.Context, identityID string, q ListQuery) (result ListResult, err error) {
	defer func() { err = withoutDetail(err) }()
	order, err := listOrder(q.Sort)
	if err != nil {
		return ListResult{}, err
	}
	if q.Counts, err = parseCountMode(string(q.Counts)); err != nil {
		return ListResult{}, err
	}
	sc, err := s.libraryScope(ctx, identityID, q)
	if err != nil {
		return ListResult{}, err
	}
	result, rows, err := readCounted(ctx, sc.client, sc.where, sc.params, libraryPage{order: order, skip: max(q.Offset, 0), limit: pageLimit(q.Limit)}, q.Counts)
	if err != nil || len(rows) == 0 {
		return result, err
	}
	if result.Rows, err = withFields(ctx, sc.client, decodeRows(rows)); err != nil {
		return ListResult{}, err
	}
	return result, withMatches(ctx, sc.client, result.Rows, sc.hits)
}

// pageLimit is how many rows a page of limit holds: the default when it names none, at most
// maxPageSize.
func pageLimit(limit int) int {
	if limit <= 0 {
		return defaultPageSize
	}
	return min(limit, maxPageSize)
}

// readCounted runs the statements mode needs: the page with its facets, or the count and then
// the page, which a count of zero skips, or one of the two alone.
func readCounted(ctx context.Context, c *arcadedb.Client, where string, params map[string]any,
	page libraryPage, mode CountMode) (ListResult, []map[string]any, error) {
	if mode == CountFacets {
		result, rows, _, err := readLibrary(ctx, c, where, params, page, facetTop)
		return result, rows, err
	}
	result := ListResult{Rows: []DocumentRow{}}
	if mode != CountNone {
		total, ingested, err := countOnly(ctx, c, where, params)
		if err != nil {
			return ListResult{}, nil, err
		}
		result.Total = total
		if !ingested || total == 0 || mode == CountOnly {
			return result, nil, nil
		}
	}
	rows, err := c.Query(ctx, page.statement(where, ""), params)
	if arcadedb.IsMissingType(err, arcadedb.IndexedDocumentType) {
		return result, nil, nil
	}
	if err != nil {
		return ListResult{}, nil, fmt.Errorf("read the library: %w", err)
	}
	return result, rows, nil
}
