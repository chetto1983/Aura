package docfields

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// facetTop is how many values a facet returns. The server refuses more than columnar.topMax, which
// compose.yaml sets to the same number.
const facetTop = 20000

// facetProperties are the stamped properties the library counts, in the order it asks for them.
var facetProperties = []string{fieldProperties["type"], fieldProperties["counterparty"], fieldProperties["tags"]}

type libraryPage struct {
	order       string
	skip, limit int
}

// statement reads the page, with facets as its FACETS clause when there is one. The manual writes
// FACETS before ORDER BY, and 26.12.1 refuses that order with a 400 (measured 2026-12-12).
func (p libraryPage) statement(where, facets string) string {
	return fmt.Sprintf("SELECT %s FROM IndexedDocument WHERE %s ORDER BY %s%s SKIP %d LIMIT %d",
		documentRowColumns, where, p.order, facets, p.skip, p.limit)
}

func facetsClause(top int) string {
	terms := make([]string, 0, len(facetProperties))
	for _, property := range facetProperties {
		terms = append(terms, fmt.Sprintf("%s TERMS TOP %d ORDER BY VALUE", property, top))
	}
	return " FACETS " + strings.Join(terms, ", ")
}

// readLibrary reads one page of the documents where admits, and the counts of all of them.
// ingested is false when nothing was ingested yet. The database counts while it reads the page;
// when it refuses the FACETS (a 400), or its counts are not complete, they come from a scan, so a
// wrong count is never shown. Any other fault is returned: a 500 or a 503 meant "no memory left"
// on the bench, and a scan needs more of it.
func readLibrary(ctx context.Context, c *arcadedb.Client, where string, params map[string]any,
	page libraryPage, top int) (result ListResult, rows []map[string]any, ingested bool, err error) {
	rows, facets, err := c.QueryTermFacets(ctx, page.statement(where, facetsClause(top)), params, facetProperties...)
	if arcadedb.IsMissingType(err, arcadedb.IndexedDocumentType) {
		return emptyLibrary(), nil, false, nil
	}
	reason := facets.Incomplete
	if refusal, ok := errors.AsType[*arcadedb.ServerError](err); ok && refusal.Status == http.StatusBadRequest {
		// Not its detail, which can quote the operator's search.
		reason = strings.TrimSpace(fmt.Sprintf("http %d %s", refusal.Status, refusal.Exception))
	} else if err != nil {
		return ListResult{}, nil, false, fmt.Errorf("read the library: %w", err)
	}
	if reason == "" {
		return countByFacets(facets), rows, true, nil
	}
	slog.Warn("document library counted by scan", "reason", reason)
	if result, ingested, err = countByScan(ctx, c, where, params); err != nil || !ingested {
		return result, nil, ingested, err
	}
	if rows, err = c.Query(ctx, page.statement(where, ""), params); err != nil {
		return ListResult{}, nil, false, fmt.Errorf("read the library: %w", err)
	}
	return result, rows, true, nil
}

// countByFacets takes the total from the type, which a document holds once or not at all. A tag's
// facet counts documents where countByScan counts list items: the two agree because a record never
// holds a tag twice (Fields.set, suggest and adopt each look for it first).
func countByFacets(facets arcadedb.TermFacets) ListResult {
	result := emptyLibrary()
	for field, property := range fieldProperties {
		facet := facets.ByProperty[property]
		result.Facets[field] = facet.Counts
		if facet.Missing > 0 {
			result.Facets["unassigned"][field] = facet.Missing
		}
	}
	for _, documents := range result.Facets["type"] {
		result.Total += documents
	}
	result.Total += result.Facets["unassigned"]["type"]
	return result
}

// countByScan is the size and the facets of every document where admits, from their rows. A
// library nothing was ingested into has no IndexedDocument type yet: it counts nothing, and
// ingested is false.
func countByScan(ctx context.Context, c *arcadedb.Client, where string, params map[string]any) (ListResult, bool, error) {
	result := emptyLibrary()
	all, err := c.Query(ctx, "SELECT df_type, df_counterparty, df_tags FROM IndexedDocument WHERE "+where, params)
	if arcadedb.IsMissingType(err, arcadedb.IndexedDocumentType) {
		return result, false, nil
	}
	if err != nil {
		return ListResult{}, false, fmt.Errorf("count the library: %w", err)
	}
	result.Total = len(all)
	for _, row := range all {
		countFacet(result.Facets["type"], row["df_type"])
		countFacet(result.Facets["counterparty"], row["df_counterparty"])
		tags := listOf(row["df_tags"])
		for _, tag := range tags {
			countFacet(result.Facets["tags"], tag)
		}
		for field, empty := range map[string]bool{"type": str(row["df_type"]) == "", "counterparty": str(row["df_counterparty"]) == "", "tags": len(tags) == 0} {
			if empty {
				result.Facets["unassigned"][field]++
			}
		}
	}
	return result, true, nil
}

// countOnly is how many documents where admits, without facets: a count needs no index of the
// fields, so it has no incomplete answer to fall back from. ingested is false when nothing was
// ingested yet.
func countOnly(ctx context.Context, c *arcadedb.Client, where string, params map[string]any) (total int, ingested bool, err error) {
	rows, err := c.Query(ctx, "SELECT count(*) AS total FROM IndexedDocument WHERE "+where, params)
	if arcadedb.IsMissingType(err, arcadedb.IndexedDocumentType) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("count the library: %w", err)
	}
	if len(rows) != 1 {
		return 0, false, fmt.Errorf("count the library: %d rows in the answer", len(rows))
	}
	n, ok := rows[0]["total"].(float64)
	if !ok {
		return 0, false, fmt.Errorf("count the library: no number in the answer")
	}
	return int(n), true, nil
}

// withoutDetail replaces an ArcadeDB fault by its status, kind and exception without the detail,
// which can quote the operator's search; the wrapping text, which may carry it too, goes with it.
func withoutDetail(err error) error {
	if fault, ok := errors.AsType[*arcadedb.ServerError](err); ok {
		return &arcadedb.ServerError{Status: fault.Status, Kind: fault.Kind, Exception: fault.Exception}
	}
	return err
}

func emptyLibrary() ListResult {
	return ListResult{Rows: []DocumentRow{}, Facets: Facets{"type": {}, "counterparty": {}, "tags": {}, "unassigned": {}}}
}

func countFacet(counts map[string]int, value any) {
	if key := str(value); key != "" {
		counts[key]++
	}
}
