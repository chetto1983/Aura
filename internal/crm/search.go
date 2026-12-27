package crm

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The sizes of a search.
const (
	DefaultSearchLimit = 5
	MaxSearchLimit     = 20
	maxQueryLength     = 255
	maxSnippetLength   = 140
)

// SearchResult is what holds a text, kind by kind and then by name.
type SearchResult struct {
	Results []Hit `json:"results"`
	Count   int   `json:"count"`
	// Truncated says of each kind whether there are more.
	Truncated Object `json:"truncated"`
}

// Hit is one record found.
type Hit struct {
	Type    string `json:"type"`
	URL     string `json:"url"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
	// Subtitle is the company of a person or a deal.
	Subtitle string `json:"subtitle"`
}

// Search finds the records whose name, or whose text in a custom field, holds query as it is
// written, in any letter case. limit is for each kind; zero is DefaultSearchLimit.
func (s *Store) Search(ctx context.Context, c Caller, query string, limit int) (SearchResult, error) {
	limit = cmp.Or(limit, DefaultSearchLimit)
	switch {
	case strings.TrimSpace(query) == "":
		return SearchResult{}, &InputError{"Il campo query è obbligatorio."}
	case utf8.RuneCountInString(query) > maxQueryLength:
		return SearchResult{}, &InputError{fmt.Sprintf("Il campo query non può superare %d caratteri.", maxQueryLength)}
	case !storable(query):
		return SearchResult{}, &InputError{"Il campo query contiene caratteri che non si possono cercare."}
	case limit < 1 || limit > MaxSearchLimit:
		return SearchResult{}, &InputError{fmt.Sprintf("Il campo limit va da 1 a %d.", MaxSearchLimit)}
	}
	fields, err := s.fields(ctx, c.WorkspaceID)
	if err != nil {
		return SearchResult{}, err
	}
	answered := SearchResult{Results: []Hit{}}
	for i := range entities {
		e := &entities[i]
		hits, err := s.searchKind(ctx, c, e, fields[e.Type], query, limit+1)
		if err != nil {
			return SearchResult{}, fmt.Errorf("search the %s: %w", e.Table, err)
		}
		answered.Truncated = append(answered.Truncated, Pair{e.hitType(), len(hits) > limit})
		answered.Results = append(answered.Results, hits[:min(len(hits), limit)]...)
	}
	answered.Count = len(answered.Results)
	return answered, nil
}

// hitType is how a search names the kind.
func (e *Entity) hitType() string {
	if e.Type == "people" {
		return "person"
	}
	return e.Type
}

func (s *Store) searchKind(ctx context.Context, c Caller, e *Entity, fields []field, query string, most int) ([]Hit, error) {
	q := &statement{}
	subtitle, join := "''", ""
	if slices.ContainsFunc(e.relations, func(r relation) bool { return r.include == "company" }) {
		subtitle = "coalesce(c.name, '')"
		join = " LEFT JOIN companies c ON c.id = r.company_id AND " + q.live("c", "companies", c.WorkspaceID)
	}
	named := like{"%" + escapeLike(query) + "%"}.on(q, "r."+e.name)
	if said := q.valuesHolding(query, fields); said != "" {
		named += " OR r.id IN (SELECT v.entity_id FROM custom_field_values v WHERE v.tenant_id = " + q.arg(c.WorkspaceID) +
			" AND v.entity_type = " + q.arg(e.Type) + " AND (" + said + "))"
	}
	sql := "SELECT r.id, r." + e.name + " AS title, " + subtitle + " AS subtitle FROM " + e.Table + " r" + join +
		" WHERE " + q.live("r", e.Table, c.WorkspaceID) + " AND (" + named + ") ORDER BY r." + e.name + ", r.id LIMIT " + q.arg(most)
	read, err := s.query(ctx, sql, q.args)
	if err != nil {
		return nil, err
	}
	hits := make([]Hit, len(read))
	for i, columns := range read {
		id, _ := columns["id"].(string)
		title, _ := columns["title"].(string)
		subtitle, _ := columns["subtitle"].(string)
		snippet := title
		if letters := []rune(title); len(letters) > maxSnippetLength {
			snippet = string(letters[:maxSnippetLength])
		}
		hits[i] = Hit{Type: e.hitType(), URL: s.url(e, id), Title: title, Snippet: snippet, Subtitle: subtitle}
	}
	return hits, nil
}

// searched are the types of custom field whose text a search reads, with how.
var searched = map[string]func(pattern test) test{
	"text":         asWritten,
	"textarea":     asWritten,
	"color-picker": asWritten,
	richType:       func(pattern test) test { return readable{pattern} },
	"email":        inList,
	"phone":        inList,
	"link":         inList,
	"domain":       inList,
}

func asWritten(pattern test) test { return pattern }

func inList(pattern test) test { return anyValue{pattern} }

// valuesHolding is the condition that the custom value `v` holds the text; empty when no field has
// any to read.
func (q *statement) valuesHolding(text string, fields []field) string {
	pattern := like{"%" + escapeLike(text) + "%"}
	digits, isPhone := phoneDigits(text)
	var parts []string
	for _, f := range fields {
		read, ok := searched[f.Type]
		if !ok {
			continue
		}
		value := "v." + fieldKinds[f.Type].column
		holds := read(pattern).on(q, value)
		if f.Type == "phone" && isPhone {
			holds = "(" + holds + " OR " + anyValue{numberHolding{digits}}.on(q, value) + ")"
		}
		parts = append(parts, "v.custom_field_id = "+q.arg(f.ID)+" AND "+holds)
	}
	return strings.Join(parts, " OR ")
}

// readable is a test on formatted text as people read it: without its tags, one block apart from
// the next, and with the characters HTML writes otherwise.
type readable struct{ test test }

// blockEnds are where a paragraph, an entry of a list or a cell ends, or a line breaks. Replacing
// fixed texts costs Postgres a fiftieth of one regular expression for all of them.
var blockEnds = []string{"</p>", "</li>", "</h", "</td>", "</th>", "<br"}

// escapes are the characters HTML writes otherwise, the ampersand last so that nothing is read twice.
var escapes = [][2]string{{"&lt;", "<"}, {"&gt;", ">"}, {"&quot;", `"`}, {"&#039;", "''"}, {"&amp;", "&"}}

func (t readable) on(q *statement, value string) string {
	text := value
	for _, end := range blockEnds {
		text = "replace(" + text + ", '" + end + "', chr(10) || '" + end + "')"
	}
	text = "regexp_replace(" + text + ", '<[^>]*>', '', 'g')"
	for _, escape := range escapes {
		text = "replace(" + text + ", '" + escape[0] + "', '" + escape[1] + "')"
	}
	return t.test.on(q, text)
}

// numberHolding is a stored phone number, apart from its extension, with these digits in it.
type numberHolding struct{ digits string }

func (t numberHolding) on(q *statement, value string) string {
	return "split_part(" + value + ", ';', 1) LIKE " + q.arg("%"+t.digits+"%") + "::text"
}

var likeAPhone = regexp.MustCompile(`^[+\d\s().\-/]+$`)

// phoneDigits are the digits of a text that can be a phone number, or part of one, however it is
// written. Fewer than four would find numbers nobody was looking for.
func phoneDigits(text string) (string, bool) {
	digits := notDigits.ReplaceAllString(text, "")
	return digits, len(digits) >= 4 && likeAPhone.MatchString(text)
}
