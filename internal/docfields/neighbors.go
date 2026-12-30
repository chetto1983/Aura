package docfields

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// Neighbors is where a document stands in a list, from zero, and the ids beside it. Position is
// nil when the list does not hold the document.
type Neighbors struct {
	Position *int   `json:"position,omitempty"`
	Previous string `json:"previous,omitempty"`
	Next     string `json:"next,omitempty"`
}

// neighborsMargin is how much wider than its page the list is read on each side, so a document
// that moved by a place since the list was read is still found there with both its neighbours.
const neighborsMargin = 2

// Neighbors finds the document in the list q asks for. q.Offset and q.Limit name the page it was
// opened from, where it usually still is. Only when it is not there, or sits on the edge of what
// was read, is it found by its own place in the order: its values, then the count of the
// documents before it and the nearest one on each side.
func (s *Store) Neighbors(ctx context.Context, identityID, documentID string, q ListQuery) (found Neighbors, err error) {
	defer func() { err = withoutDetail(err) }()
	column, desc, err := sortKey(q.Sort)
	if err != nil {
		return Neighbors{}, err
	}
	sc, err := s.libraryScope(ctx, identityID, q)
	if err != nil {
		return Neighbors{}, err
	}
	found, answered, err := neighborsOnPage(ctx, sc.client, sc.where, sc.params, orderBy(column, desc, false), documentID, max(q.Offset, 0), pageLimit(q.Limit))
	if answered || err != nil {
		return found, err
	}
	return neighborsByPlace(ctx, sc.client, sc.where, sc.params, column, desc, documentID)
}

// neighborsOnPage answers from the page, read neighborsMargin rows wider on each side, when the
// document is there and neither on the first row of a window that starts after the list's first,
// nor on the last row of a full window: there a neighbour may lie outside what was read.
func neighborsOnPage(ctx context.Context, c *arcadedb.Client, where string, params map[string]any, order, documentID string,
	offset, limit int) (found Neighbors, answered bool, err error) {
	skip := max(offset-neighborsMargin, 0)
	window := offset + limit + neighborsMargin - skip
	rows, err := c.Query(ctx, fmt.Sprintf("SELECT search_document_id FROM IndexedDocument WHERE %s ORDER BY %s SKIP %d LIMIT %d",
		where, order, skip, window), params)
	if arcadedb.IsMissingType(err, arcadedb.IndexedDocumentType) {
		return Neighbors{}, true, nil
	}
	if err != nil {
		return Neighbors{}, false, fmt.Errorf("read the page of a document: %w", err)
	}
	i := slices.IndexFunc(rows, func(row map[string]any) bool { return str(row["search_document_id"]) == documentID })
	if i < 0 || i == 0 && skip > 0 || i == len(rows)-1 && len(rows) == window {
		return Neighbors{}, false, nil
	}
	position := skip + i
	found = Neighbors{Position: &position}
	if i > 0 {
		found.Previous = str(rows[i-1]["search_document_id"])
	}
	if i+1 < len(rows) {
		found.Next = str(rows[i+1]["search_document_id"])
	}
	return found, true, nil
}

// neighborsByPlace reads the document's own sort value and key under the list's filter, and from
// them its position and the nearest document on each side. A filter that no longer admits the
// document answers Neighbors{}.
func neighborsByPlace(ctx context.Context, c *arcadedb.Client, where string, params map[string]any, column string, desc bool, documentID string) (Neighbors, error) {
	expr := compared(column)
	p := maps.Clone(params)
	p["at_id"] = documentID
	at, err := c.Query(ctx, "SELECT source_key, "+expr+" AS at_value FROM IndexedDocument WHERE search_document_id = :at_id AND "+where, p)
	if err != nil {
		return Neighbors{}, fmt.Errorf("read the place of a document: %w", err)
	}
	if len(at) == 0 {
		return Neighbors{}, nil
	}
	p["at_key"] = at[0]["source_key"]
	null := at[0]["at_value"] == nil
	if !null {
		p["at_value"] = at[0]["at_value"]
	}
	before, after := asValue(precedes(expr, desc, null, "<")), asValue(precedes(expr, !desc, null, ">"))
	position, _, err := countOnly(ctx, c, where+" AND "+before, p)
	if err != nil {
		return Neighbors{}, err
	}
	found := Neighbors{Position: &position}
	if found.Previous, err = firstDocument(ctx, c, where+" AND "+before, orderBy(column, !desc, true), p); err != nil {
		return Neighbors{}, err
	}
	if found.Next, err = firstDocument(ctx, c, where+" AND "+after, orderBy(column, desc, false), p); err != nil {
		return Neighbors{}, err
	}
	return found, nil
}

// compared is the expression Neighbors compares a sort column as.
func compared(column string) string {
	if column != "indexed_at" {
		return column
	}
	// Compared as fixed-width text, which sorts as the date does: on the column itself, the
	// planner reads the date index once per file extension the filter names, 28 s at 128,000
	// documents (measured 2026-12-12). In UTC, so the repeated hour of a daylight-saving change
	// cannot sort out of order.
	return "indexed_at.format('yyyy-MM-dd HH:mm:ss.SSS', 'UTC')"
}

// precedes is the documents an order by c, descending or not, puts before the one whose value is
// :at_value, or null, and whose key is :at_key, with key the comparison that breaks a tie: "<"
// gives the documents before it, and the reversed order with ">" those after it. A missing value
// comes first in an ascending order and last in a descending one.
func precedes(c string, desc, null bool, key string) string {
	tie := func(same string) string { return "(" + same + " AND source_key " + key + " :at_key)" }
	switch {
	case !desc && null:
		return tie(c + " IS NULL")
	case !desc:
		return "(" + c + " IS NULL OR " + c + " < :at_value OR " + tie(c+" = :at_value") + ")"
	case null:
		return "(" + c + " IS NOT NULL OR " + tie(c+" IS NULL") + ")"
	}
	return "(" + c + " > :at_value OR " + tie(c+" = :at_value") + ")"
}

// firstDocument is the id of the first document where admits in order, or "" when there is none.
func firstDocument(ctx context.Context, c *arcadedb.Client, where, order string, params map[string]any) (string, error) {
	rows, err := c.Query(ctx, "SELECT search_document_id FROM IndexedDocument WHERE "+where+" ORDER BY "+order+" LIMIT 1", params)
	if err != nil {
		return "", fmt.Errorf("read a neighbour of a document: %w", err)
	}
	if len(rows) == 0 {
		return "", nil
	}
	return str(rows[0]["search_document_id"]), nil
}
