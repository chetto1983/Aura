package docfields

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/chetto1983/aura/internal/arcadedb"
)

// CustomFilter compares canonical custom value keys, rather than display values.
type CustomFilter struct {
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value,omitempty"`
}

func validateWorkspaceQuery(q ListQuery) error {
	if !validFileType(q.FileType) {
		return invalid("unknown file type %q", q.FileType)
	}
	if q.SearchMode != "" && q.SearchMode != "name" && q.SearchMode != "content" {
		return invalid("unknown search mode %q", q.SearchMode)
	}
	for _, field := range q.Unassigned {
		if _, ok := fieldProperties[field]; !ok {
			return invalid("unknown field %q to find unassigned", field)
		}
	}
	if len(q.Search) > 16384 || len(q.Note) > 16384 || len(q.Custom) > 50 || len(q.SourceKeys)+len(q.SourcePrefixes) > 200 || len(q.DocumentIDs) > 200 {
		return invalid("document query exceeds its bounds")
	}
	for _, f := range q.Custom {
		if !strings.HasPrefix(f.Field, customFieldPrefix) || len(f.Field) <= len(customFieldPrefix) || len(f.Field) > 256 {
			return invalid("invalid custom field %q", f.Field)
		}
		if f.Operator != "eq" && f.Operator != "unassigned" {
			return invalid("unknown custom filter operator %q", f.Operator)
		}
		if (f.Operator == "eq" && strings.TrimSpace(f.Value) == "") || (f.Operator == "unassigned" && f.Value != "") || len(f.Value) > 4096 {
			return invalid("invalid custom filter value")
		}
	}
	return nil
}

// inboxFilled keeps out of the inbox what no fill pass has seen: a paper still to fill, and those
// from before.
const inboxFilled = "df_fill = '" + fillFilled + "' AND " + openable

func workspacePredicates(q ListQuery, params map[string]any, stored bool) []string {
	var out []string
	if predicate := fileTypePredicate(q.FileType, params, stored); predicate != "" {
		out = append(out, predicate)
	}
	if strings.TrimSpace(q.Note) != "" {
		params["note_search"] = lucenePhrase(q.Note)
		out = append(out, "source_key IN (SELECT source_key FROM DocumentFields WHERE record_id IN "+
			"(SELECT record_id FROM "+arcadedb.DocumentNoteType+" WHERE SEARCH_INDEX('"+arcadedb.DocumentNoteType+"[text]', :note_search)))")
	}
	switch {
	case q.Inbox && stored:
		out = append(out, "df_reviewed_at IS NULL", inboxFilled)
	case q.Inbox:
		out = append(out, "source_key NOT IN (SELECT source_key FROM DocumentFields WHERE reviewed_at IS NOT NULL)", inboxFilled)
	}
	if scope := arcadedb.SourcePredicate(q.SourceKeys, q.SourcePrefixes, params); scope != "" {
		out = append(out, scope)
	}
	if len(q.DocumentIDs) > 0 {
		params["document_ids"] = q.DocumentIDs
		out = append(out, "search_document_id IN :document_ids")
	}
	for i, f := range q.Custom {
		field, value := fmt.Sprintf("custom_field_%d", i), fmt.Sprintf("custom_value_%d", i)
		params[field] = f.Field
		predicate := "field = :" + field
		if !q.Fields.IncludeUnreviewed {
			predicate += ` AND (set_by = 'operator' OR accepted = true)`
		}
		operator := "IN"
		if f.Operator == "eq" {
			params[value] = f.Value
			predicate += " AND value_key = :" + value
		} else {
			operator = "NOT IN"
		}
		out = append(out, "source_key "+operator+" (SELECT source_key FROM DocumentFields WHERE values CONTAINS ("+predicate+"))")
	}
	return out
}

const (
	admitsNothing = "1 = 0"
	// Not LIKE: it has no way to write a backslash at the end of what it looks for (26.12.1, QueryHelper.like).
	nameHoldsIt = "file_name.toLowerCase().indexOf(:search) > -1"
	textHoldsIt = "source_key IN :content_keys"
)

// asValue asks a condition as the value of an if(), which the planner leaves whole: an OR in the WHERE it
// splits into blocks, each beside the other filters. Measured 2026-12-30 on 26.12.1, a word that 20,000
// documents hold, inside a folder: the page in 0.9 s, and 0.2 s asked so.
func asValue(condition string) string { return "if((" + condition + "), true, false) = true" }

// searchPredicate is what q's search admits, "" when it has none, and the text's matches when it
// looked there: one reading of the passages, or the one remembered from the last minutes while the
// library has not changed.
func (s *Store) searchPredicate(ctx context.Context, identityID string, c *arcadedb.Client, q ListQuery, params map[string]any) (string, *contentHits, error) {
	search := strings.TrimSpace(q.Search)
	if search == "" {
		return "", nil, nil
	}
	if q.SearchMode != "content" {
		params["search"] = strings.ToLower(search)
	}
	if q.SearchMode == "name" {
		return nameHoldsIt, nil, nil
	}
	ingested, err := hasIndexedDocuments(ctx, c)
	if err != nil {
		return "", nil, err
	}
	if !ingested {
		return admitsNothing, nil, nil
	}
	version, err := readLibraryVersion(ctx, c)
	if err != nil {
		return "", nil, err
	}
	phrase := lucenePhrase(search)
	hits, err := s.searches.hits(ctx, identityID, phrase, version, s.now(), func(ctx context.Context) (contentHits, error) {
		return readContentHits(ctx, c, phrase)
	})
	if err != nil {
		return "", nil, err
	}
	params["content_keys"] = hits.keys
	switch {
	case q.SearchMode != "content":
		return asValue(nameHoldsIt + " OR " + textHoldsIt), &hits, nil
	case len(hits.keys) == 0:
		return admitsNothing, &hits, nil
	}
	return textHoldsIt, &hits, nil
}

// lucenePhrase quotes a search as one Lucene phrase, so SEARCH_INDEX matches it literally
// (https://docs.arcadedb.com/arcadedb/how-to/data-modeling/full-text-index).
func lucenePhrase(search string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(strings.TrimSpace(search)) + `"`
}

// PassageMatch is where a search matched a document: the passage's text, and its place
// as the document search cites it, chars=<start>-<end> or ordinal=<n>.
type PassageMatch struct {
	Text    string `json:"text"`
	Locator string `json:"locator"`
}

// contentHits is one reading of the text for a search: the documents holding the phrase, by key, each
// with the record id of its best passage.
type contentHits struct {
	keys []string
	best map[string]string // source_key → @rid of its best passage
}

// contentHitsStatement reads every passage holding the phrase, best score first ($score,
// full-text-index docs), so each document's first row is its best passage. The rid breaks a tie.
const contentHitsStatement = "SELECT @rid AS rid, source_key FROM Passage " +
	"WHERE SEARCH_INDEX('Passage[text]', :content_search) = true ORDER BY $score DESC, @rid"

// readContentHits searches the passages once for phrase, a query lucenePhrase wrote. The rows,
// counts and neighbours of a request then filter by the keys it found: a sub-query would search
// again in every statement, 2 to 5 times per request (measured 2026-12-14 on 100,000 documents).
func readContentHits(ctx context.Context, c *arcadedb.Client, phrase string) (contentHits, error) {
	rows, err := c.Query(ctx, contentHitsStatement, map[string]any{"content_search": phrase})
	if err != nil {
		return contentHits{}, fmt.Errorf("search the passages: %w", err)
	}
	hits := contentHits{keys: []string{}, best: map[string]string{}}
	for _, row := range rows {
		key := str(row["source_key"])
		if _, seen := hits.best[key]; !seen {
			hits.best[key] = str(row["rid"])
			hits.keys = append(hits.keys, key)
		}
	}
	return hits, nil
}

// libraryVersionStatement costs far less than the reading it saves, 1-8 s on 100,000 documents (measured
// 2026-12-14). The newest stamp is read over a subquery, as the pass's gate reads it (pass_gate.go).
const libraryVersionStatement = "SELECT $p[0].n AS passages, $d[0].at AS latest" +
	" LET $p = (SELECT count(*) AS n FROM Passage), $d = (SELECT max(indexed_at) AS at FROM (SELECT indexed_at FROM IndexedDocument))"

func readLibraryVersion(ctx context.Context, c *arcadedb.Client) (libraryVersion, error) {
	rows, err := c.Query(ctx, libraryVersionStatement, nil)
	if err != nil {
		return libraryVersion{}, fmt.Errorf("read the library's version: %w", err)
	}
	if len(rows) != 1 {
		return libraryVersion{}, fmt.Errorf("read the library's version: %d rows in the answer", len(rows))
	}
	passages, ok := rows[0]["passages"].(float64)
	if !ok {
		return libraryVersion{}, fmt.Errorf("read the library's version: no passage count in the answer")
	}
	return libraryVersion{passages: int64(passages), latest: str(rows[0]["latest"])}, nil
}

// withMatches gives each row the passage hits names for it; a row found by its name alone has none.
// A remembered record id may since hold another document's passage, as after a re-ingest, so a passage
// counts only for the document it was asked for.
func withMatches(ctx context.Context, c *arcadedb.Client, rows []DocumentRow, hits *contentHits) error {
	if hits == nil || len(rows) == 0 {
		return nil
	}
	asked := make(map[string]string, len(rows)) // @rid → source_key
	for _, row := range rows {
		if rid, ok := hits.best[row.SourceKey]; ok {
			asked[rid] = row.SourceKey
		}
	}
	if len(asked) == 0 {
		return nil
	}
	passages, err := c.Query(ctx,
		"SELECT @rid AS rid, source_key, text, ordinal, char_start, char_end FROM Passage WHERE @rid IN :rids",
		map[string]any{"rids": slices.Collect(maps.Keys(asked))})
	if err != nil {
		return fmt.Errorf("read the matching passages: %w", err)
	}
	best := make(map[string]*PassageMatch, len(passages))
	for _, p := range passages {
		if key := str(p["source_key"]); asked[str(p["rid"])] == key {
			best[key] = &PassageMatch{Text: str(p["text"]), Locator: passageLocator(p)}
		}
	}
	for i := range rows {
		rows[i].Match = best[rows[i].SourceKey]
	}
	return nil
}

func passageLocator(p map[string]any) string {
	start, startOK := p["char_start"].(float64)
	end, endOK := p["char_end"].(float64)
	if startOK && endOK {
		return "chars=" + strconv.FormatInt(int64(start), 10) + "-" + strconv.FormatInt(int64(end), 10)
	}
	ordinal, _ := p["ordinal"].(float64)
	return "ordinal=" + strconv.FormatInt(int64(ordinal), 10)
}
