package docfields

import (
	"context"
	"fmt"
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

func workspacePredicates(q ListQuery, params map[string]any, stored bool) []string {
	var out []string
	if predicate := fileTypePredicate(q.FileType, params, stored); predicate != "" {
		out = append(out, predicate)
	}
	if q.SearchMode == "content" && strings.TrimSpace(q.Search) != "" {
		params["content_search"] = lucenePhrase(q.Search)
		out = append(out, "source_key IN (SELECT source_key FROM Passage WHERE SEARCH_INDEX('Passage[text]', :content_search))")
	}
	if strings.TrimSpace(q.Note) != "" {
		params["note_search"] = lucenePhrase(q.Note)
		out = append(out, "source_key IN (SELECT source_key FROM DocumentFields WHERE record_id IN "+
			"(SELECT record_id FROM "+arcadedb.DocumentNoteType+" WHERE SEARCH_INDEX('"+arcadedb.DocumentNoteType+"[text]', :note_search)))")
	}
	switch {
	case q.Inbox && stored:
		out = append(out, "df_reviewed_at IS NULL")
	case q.Inbox:
		out = append(out, "source_key NOT IN (SELECT source_key FROM DocumentFields WHERE reviewed_at IS NOT NULL)")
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

// lucenePhrase quotes a search as one Lucene phrase, so SEARCH_INDEX matches it literally
// (https://docs.arcadedb.com/arcadedb/how-to/data-modeling/full-text-index).
func lucenePhrase(search string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(strings.TrimSpace(search)) + `"`
}

// PassageMatch is where a content search matched a document: the passage's text, and its place
// as the document search cites it, chars=<start>-<end> or ordinal=<n>.
type PassageMatch struct {
	Text    string `json:"text"`
	Locator string `json:"locator"`
}

// bestPassagesStatement re-runs the content filter's SEARCH_INDEX over the page's documents only,
// best score first ($score, full-text-index docs).
const bestPassagesStatement = "SELECT source_key, text, ordinal, char_start, char_end, $score AS score FROM Passage " +
	"WHERE SEARCH_INDEX('Passage[text]', :content_search) = true AND source_key IN :page_keys ORDER BY $score DESC"

// withMatches gives each row of a content search its best-scoring passage; any other search
// leaves rows without one.
func withMatches(ctx context.Context, c *arcadedb.Client, rows []DocumentRow, params map[string]any) error {
	search, ok := params["content_search"]
	if !ok || len(rows) == 0 {
		return nil
	}
	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		keys = append(keys, row.SourceKey)
	}
	passages, err := c.Query(ctx, bestPassagesStatement, map[string]any{"content_search": search, "page_keys": keys})
	if err != nil {
		return fmt.Errorf("read the matching passages: %w", err)
	}
	best := map[string]*PassageMatch{}
	for _, p := range passages {
		key := str(p["source_key"])
		if _, seen := best[key]; !seen {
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
