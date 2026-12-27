package crm

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// statement collects the values of a query's parameters. The query's text is built from fixed names
// only.
type statement struct{ args []any }

// arg takes a value and answers the placeholder that stands for it.
func (q *statement) arg(value any) string {
	q.args = append(q.args, value)
	return fmt.Sprintf("$%d", len(q.args))
}

// live is the condition that a row of the alias is a record of the workspace that was not deleted.
// A person is named by a record of the workspace, which is what lets them be read.
func (q *statement) live(alias, table, workspaceID string) string {
	if table == usersTable {
		return "true"
	}
	return alias + ".workspace_id = " + q.arg(workspaceID) + " AND " + alias + ".deleted_at IS NULL"
}

// columns are what is read of a row of e under the alias.
func columns(e *Entity, alias string) string {
	names := append([]string{"id", e.name, "creation_source", "created_at", "updated_at"}, e.refs...)
	for i, name := range names {
		names[i] = alias + "." + name
	}
	return strings.Join(names, ", ")
}

// valueJoin joins to the record `r`, under the alias, its value of one custom field.
func (q *statement) valueJoin(alias, workspaceID, entity, fieldID string) string {
	return " LEFT JOIN custom_field_values " + alias + " ON " + alias + ".tenant_id = " + q.arg(workspaceID) +
		" AND " + alias + ".entity_type = " + q.arg(entity) + " AND " + alias + ".entity_id = r.id AND " +
		alias + ".custom_field_id = " + q.arg(fieldID)
}

// userColumns are what an answer says of a person.
const userColumns = "t.id, t.name, t.email"

// ownColumns are what is read of e's own rows under the alias `r`: the record's columns and its
// creator.
func ownColumns(e *Entity) string { return columns(e, "r") + ", r.creator_id" }

// counts are the columns, each after a comma, that count each relation asked of the row `r`.
func (q *statement) counts(workspaceID string, asked []included) string {
	var list strings.Builder
	for _, one := range asked {
		rel := one.relation
		if !one.counts {
			continue
		}
		list.WriteString(", (SELECT count(*) FROM " + rel.table + " t WHERE " + rel.match + " AND " +
			q.live("t", rel.table, workspaceID) + ") AS " + rel.attribute())
	}
	return list.String()
}

// query runs a statement and answers each row by column name.
func (s *Store) query(ctx context.Context, sql string, args []any) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToMap)
}

// takeTotal reads and removes the `total` each row carries, how many there are in all.
func takeTotal(rows []map[string]any) int {
	total := 0
	for _, columns := range rows {
		all, _ := columns["total"].(int64)
		total = int(all)
		delete(columns, "total")
	}
	return total
}

// row is one record as it was read: its own columns, then what is added to them.
type row struct {
	entity *Entity
	id     string
	// attrs are the columns by name, the counts asked and custom_fields.
	attrs map[string]any
}

// asRow takes what a query on e answered: moments as text, the id apart.
func asRow(e *Entity, read map[string]any) *row {
	attrs := maps.Clone(read)
	id, _ := attrs["id"].(string)
	delete(attrs, "id")
	for name, value := range attrs {
		if at, ok := value.(time.Time); ok {
			attrs[name] = moment(at)
		}
	}
	return &row{entity: e, id: id, attrs: attrs}
}
