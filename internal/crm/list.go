package crm

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
)

// ListQuery is what a list is asked.
type ListQuery struct {
	// Filter is as ParseFilter reads it.
	Filter  map[string]any
	Sort    Sort
	Include []string
	// Page starts at 1; zero is 1. PerPage zero is DefaultPerPage.
	Page, PerPage int
}

// Sort is the order of a list; the zero value is newest first.
type Sort struct {
	Field string
	Desc  bool
}

// The sizes of a list.
const (
	DefaultPerPage = 15
	MaxPerPage     = 25
	MaxPage        = 1_000_000
)

// Page is one page of a list.
type Page struct {
	Items    []Record `json:"items"`
	Page     int      `json:"page"`
	PerPage  int      `json:"per_page"`
	Total    int      `json:"total"`
	HasMore  bool     `json:"has_more"`
	NextPage *int     `json:"next_page"`
}

// List answers one page of the records of a kind, with one query for the page and its total.
func (s *Store) List(ctx context.Context, c Caller, e Entity, q ListQuery) (Page, error) {
	page, perPage := cmp.Or(q.Page, 1), cmp.Or(q.PerPage, DefaultPerPage)
	if page < 1 || page > MaxPage || perPage < 1 || perPage > MaxPerPage {
		return Page{}, &InputError{fmt.Sprintf("La pagina va da 1 a %d, con al massimo %d record per pagina.", MaxPage, MaxPerPage)}
	}
	asked, err := e.listIncludes(q.Include)
	if err != nil {
		return Page{}, err
	}
	fields, err := s.fields(ctx, c.WorkspaceID)
	if err != nil {
		return Page{}, err
	}
	set, err := s.fieldSet(c, &e, fields)
	if err != nil {
		return Page{}, err
	}
	filter, err := ParseFilter(q.Filter, set)
	if err != nil {
		return Page{}, err
	}
	sql := &statement{}
	order, err := sql.order(&e, fields, c.WorkspaceID, q.Sort)
	if err != nil {
		return Page{}, err
	}
	matched := "SELECT " + ownColumns(&e) + ", " + order.key + " FROM " + e.Table + " r" +
		order.joins + " WHERE " + sql.live("r", e.Table, c.WorkspaceID) + " AND " + filter.SQL(&sql.args)
	// The total is joined to the page, not read from it, so that a page past the end still has it. The
	// relations are counted outside, as `r`, for the rows of the page only.
	paged := "WITH matched AS (" + matched + ") SELECT n.total, r.*" + sql.counts(c.WorkspaceID, asked) +
		" FROM (SELECT count(*) AS total FROM matched) n LEFT JOIN (SELECT * FROM matched ORDER BY " + order.by +
		" LIMIT " + sql.arg(perPage) + " OFFSET " + sql.arg((page-1)*perPage) + ") r ON true ORDER BY " + order.by
	read, err := s.query(ctx, paged, sql.args)
	if err != nil {
		return Page{}, fmt.Errorf("list the %s: %w", e.Table, err)
	}
	total := takeTotal(read)
	for _, columns := range read {
		for _, key := range order.keys {
			delete(columns, key)
		}
	}
	// An empty page is one row of nothing beside the total.
	read = slices.DeleteFunc(read, func(columns map[string]any) bool { return columns["id"] == nil })
	records, err := s.answer(ctx, c, &e, fields, read, asked)
	if err != nil {
		return Page{}, err
	}
	answered := Page{Items: records, Page: page, PerPage: perPage, Total: total, HasMore: page*perPage < total}
	if answered.HasMore {
		next := page + 1
		answered.NextPage = &next
	}
	return answered, nil
}

// listIncludes reads what a list is asked beside its records; it refuses what it cannot give.
func (e Entity) listIncludes(names []string) ([]included, error) {
	var asked []included
	var lists, unknown []string
	for _, name := range names {
		one, ok := e.include(name, false)
		switch {
		case ok:
			asked = alsoAsked(asked, one)
		case one.relation.include != "" && one.relation.many() && !one.relation.ofActivity():
			lists = append(lists, name)
		default:
			unknown = append(unknown, name)
		}
	}
	if len(lists) > 0 {
		return nil, &InputError{fmt.Sprintf("Un elenco non riporta le liste collegate (%s): chiedi il singolo record, oppure il relativo conteggio.",
			strings.Join(lists, ", "))}
	}
	if len(unknown) > 0 {
		return nil, &InputError{fmt.Sprintf("Include non ammessi: %s. Ammessi: %s.",
			strings.Join(unknown, ", "), strings.Join(e.includeNames(), ", "))}
	}
	return asked, nil
}

// ordering is the ORDER BY of a list: the column it adds to the rows it reads, the joins that
// column needs, and the clause.
type ordering struct {
	key, joins, by string
	// keys are the columns added, which are not part of a record.
	keys []string
}

// order builds the order asked: the field, empty values last in both directions, then the id.
func (q *statement) order(e *Entity, fields customFields, workspaceID string, sort Sort) (ordering, error) {
	if sort.Field == "" {
		sort = Sort{Field: "created_at", Desc: true}
	}
	direction, reversed := " ASC NULLS LAST", " DESC NULLS LAST"
	if sort.Desc {
		direction, reversed = reversed, direction
	}
	natives := []string{e.name, "created_at", "updated_at"}
	if slices.Contains(natives, sort.Field) {
		return ordering{
			key: "r." + sort.Field + " AS sort_key", by: "sort_key" + direction + ", id", keys: []string{"sort_key"},
		}, nil
	}
	allowed := natives
	for _, f := range fields[e.Type] {
		kind := fieldKinds[f.Type]
		if !kind.sortable {
			continue
		}
		allowed = append(allowed, f.Code)
		if f.Code != sort.Field {
			continue
		}
		joins := " LEFT JOIN custom_field_values v ON v.tenant_id = " + q.arg(workspaceID) + " AND v.entity_type = " + q.arg(e.Type) +
			" AND v.entity_id = r.id AND v.custom_field_id = " + q.arg(f.ID)
		if !kind.choice {
			return ordering{
				key: "v." + kind.column + " AS sort_key", joins: joins, by: "sort_key" + direction + ", id", keys: []string{"sort_key"},
			}, nil
		}
		// A choice is ordered as people see its options (WorkspaceFields), those of one rank the last
		// made first.
		return ordering{
			key:   "o.sort_order AS sort_key, o.id AS sort_option",
			joins: joins + " LEFT JOIN custom_field_options o ON o.id = v.string_value AND o.custom_field_id = v.custom_field_id",
			by:    "sort_key" + direction + ", sort_option" + reversed + ", id",
			keys:  []string{"sort_key", "sort_option"},
		}, nil
	}
	return ordering{}, &InputError{fmt.Sprintf("Non si può ordinare per %q. Campi ammessi: %s.", sort.Field, strings.Join(allowed, ", "))}
}
