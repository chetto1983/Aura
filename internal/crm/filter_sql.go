package crm

import (
	"strings"
	"time"
)

// condition is one part of a filter. Its SQL is about the record `r`, and is true or false, never
// null: $not would lose the records where a value is missing.
type condition interface{ sql(q *statement) string }

type (
	// all hold; none at all is true.
	all []condition
	// either holds.
	either []condition
	not    struct{ condition }
	// holds is a test on a value of the record; without the value it fails.
	holds struct {
		on   place
		test test
	}
	// linkedTo is a relation that leads to one of ids, or to anything if there are none.
	linkedTo struct {
		relation  relation
		workspace string
		ids       []string
	}
	// stale is a deal made before a moment, with nothing in its history since.
	stale struct {
		since     time.Time
		workspace string
	}
)

// place is where a value is: a column of the record or, with a field, the column of its custom
// values.
type place struct{ column, field, entity, workspace string }

func (c all) sql(q *statement) string {
	if len(c) == 0 {
		return "true"
	}
	return joined(q, c, " AND ")
}

func (c either) sql(q *statement) string { return joined(q, c, " OR ") }

func joined(q *statement, conditions []condition, by string) string {
	parts := make([]string, len(conditions))
	for i, c := range conditions {
		parts[i] = c.sql(q)
	}
	return "(" + strings.Join(parts, by) + ")"
}

func (c not) sql(q *statement) string { return "NOT " + c.condition.sql(q) }

func (c holds) sql(q *statement) string {
	if c.on.field == "" {
		column := "r." + c.on.column
		return "(" + column + " IS NOT NULL AND " + c.test.on(q, column) + ")"
	}
	return "EXISTS (SELECT 1 FROM custom_field_values v WHERE v.tenant_id = " + q.arg(c.on.workspace) + " AND v.entity_type = " + q.arg(c.on.entity) +
		" AND v.entity_id = r.id AND v.custom_field_id = " + q.arg(c.on.field) + " AND " + c.test.on(q, "v."+c.on.column) + ")"
}

func (c linkedTo) sql(q *statement) string {
	among := ""
	if c.ids != nil {
		among = " AND t.id = ANY (" + q.arg(c.ids) + "::char(26)[])"
	}
	return "EXISTS (SELECT 1 FROM " + c.relation.table + " t WHERE " + c.relation.match + " AND " +
		q.live("t", c.relation.table, c.workspace) + among + ")"
}

func (c stale) sql(q *statement) string {
	since := q.arg(c.since) + "::timestamp"
	return "(r.created_at IS NOT NULL AND r.created_at < " + since + " AND NOT EXISTS (SELECT 1 FROM activity_log l WHERE l.workspace_id = " +
		q.arg(c.workspace) + " AND l.subject_type = 'opportunity' AND l.subject_id = r.id AND l.created_at >= " + since + "))"
}

// test is what is asked of a value.
type test interface {
	on(q *statement, value string) string
}

type (
	// filled is any value but an empty text or list; column is where it is kept.
	filled struct{ column string }
	// compare is an operator of SQL with a value of the column's type.
	compare struct {
		operator string
		value    any
		kind     string
	}
	during struct{ begins, ends time.Time }
	// like is a pattern whose text is already escaped, in any letter case.
	like  struct{ pattern string }
	among struct{ values []string }
	// alike is equal to one of the values once both are spelled the same way.
	alike struct {
		by     spelling
		values []string
	}
	// anyValue is a test on each value of a list.
	anyValue struct{ test test }
)

func (t filled) on(_ *statement, value string) string {
	switch t.column {
	case jsonColumn:
		return "json_array_length(" + asList(value) + ") > 0"
	case textColumn, stringColumn:
		return value + " IS NOT NULL AND " + value + " <> ''"
	case "name", "title":
		return value + " <> ''"
	}
	return value + " IS NOT NULL"
}

func (t compare) on(q *statement, value string) string {
	return value + " " + t.operator + " " + q.arg(t.value) + "::" + t.kind
}

func (t during) on(q *statement, value string) string {
	return value + " >= " + q.arg(t.begins) + "::timestamp AND " + value + " < " + q.arg(t.ends) + "::timestamp"
}

func (t like) on(q *statement, value string) string {
	return value + " ILIKE " + q.arg(t.pattern) + `::text ESCAPE '\'`
}

func (t among) on(q *statement, value string) string {
	return value + " = ANY (" + q.arg(t.values) + "::text[])"
}

func (t alike) on(q *statement, value string) string {
	return t.by.stored(value) + " = ANY (SELECT " + t.by.asked("x.value") + " FROM unnest(" + q.arg(t.values) + "::text[]) x (value))"
}

func (t anyValue) on(q *statement, value string) string {
	return "EXISTS (SELECT 1 FROM json_array_elements_text(" + asList(value) + ") e (value) WHERE " + t.test.on(q, "e.value") + ")"
}

// asList is the JSON of a column as a list. Postgres cannot open a JSON null, and one must not fail
// the query for every record.
func asList(value string) string {
	return "CASE json_typeof(" + value + ") WHEN 'array' THEN " + value + " ELSE '[]' END"
}

// spelling is how a value kept and one asked for are written before they are compared. Postgres
// writes both, so that letter case is folded once.
type spelling struct{ stored, asked func(value string) string }

func sameSpelling(write func(string) string) spelling { return spelling{write, write} }

func lower(value string) string { return "lower(" + value + ")" }

func trimmed(value string) string { return lower("btrim(" + value + ")") }

func withoutScheme(value string) string {
	return "regexp_replace(" + lower(value) + ", '^[a-z][a-z0-9+.-]*://', '')"
}

// address is a link without what may be written or not: the scheme and the final slashes.
func address(value string) string { return "rtrim(" + withoutScheme(value) + ", '/')" }

func host(value string) string {
	return "substring(" + withoutScheme(value) + `, '^(?:[^/?#@]*@)?(?:www\.)?([^/?#:]+)')`
}

func hostOfEmail(value string) string { return "substring(" + lower(value) + ", '@([^@]+)$')" }

// spelled is the spelling of each type of list whose values people type.
var spelled = map[string]spelling{
	"tags-input":     sameSpelling(trimmed),
	"email":          sameSpelling(lower),
	"phone":          sameSpelling(func(value string) string { return value }),
	"link":           sameSpelling(address),
	"domain":         sameSpelling(host),
	hostOf + "link":  sameSpelling(host),
	hostOf + "email": {stored: hostOfEmail, asked: lower},
}
