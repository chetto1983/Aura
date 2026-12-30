package crm

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/crm/crmdb"
)

// Create saves a new record with its custom fields, its links and its history, all of them or nothing, and
// answers it as Get does. Everything wrong with the write is refused at once.
func (s *Store) Create(ctx context.Context, c Caller, o Origin, e Entity, w Write) (Record, error) {
	w, err := s.prepare(ctx, c, e, w.withName(e))
	if err != nil {
		return Record{}, err
	}
	var made Record
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		inside := s.in(tx)
		w, err := inside.bring(ctx, c, e, w)
		if err != nil {
			return err
		}
		made, err = inside.create(ctx, c, o, e, w)
		return err
	})
	if err != nil {
		return Record{}, err
	}
	return made, nil
}

func (s *Store) create(ctx context.Context, c Caller, o Origin, e Entity, w Write) (Record, error) {
	checked, err := s.check(ctx, c, e, w, holding{})
	if err != nil {
		return Record{}, err
	}
	id, now := crmdb.NewID(), s.now()
	if err := s.makeTags(ctx, c, checked.values, holding{}, now); err != nil {
		return Record{}, err
	}
	q := &statement{}
	columns := append([]string{"id", "workspace_id", "creator_id", "creation_source", e.name, "created_at", "updated_at"}, e.refs...)
	given := []string{q.arg(id), q.arg(c.WorkspaceID), q.arg(c.UserID), q.arg(o.Source), q.arg(*w.Name), q.arg(now), q.arg(now)}
	for _, column := range e.refs {
		given = append(given, q.arg(w.Refs[column]))
	}
	if _, err := s.db.Exec(ctx, "INSERT INTO "+e.Table+" ("+strings.Join(columns, ", ")+") VALUES ("+strings.Join(given, ", ")+")", q.args...); err != nil {
		return Record{}, fmt.Errorf("write the %s: %w", e.Type, err)
	}
	if err := s.addValues(ctx, c, e, id, checked.values); err != nil {
		return Record{}, err
	}
	saved := save{caller: c, origin: o, entity: e, id: id, at: now}
	saved.add("created", map[string]any{"attributes": map[string]any{e.name: *w.Name}})
	for _, v := range checked.values {
		if !v.empty() {
			saved.change(v.field.Code, v.field.Name, v.field.Type, none, v.logged())
		}
	}
	for _, link := range e.links {
		linked := w.Links[link.argument]
		if err := s.addLinks(ctx, e, id, link, linked); err != nil {
			return Record{}, err
		}
		for _, one := range linked {
			saved.change(link.code(), link.label, "relation", none, logged(one, checked.names[link.table][one]))
		}
	}
	if err := s.moveFiles(ctx, c, saved, checked.files); err != nil {
		return Record{}, err
	}
	if err := s.addHistory(ctx, saved); err != nil {
		return Record{}, err
	}
	return s.Get(ctx, c, e, id, nil)
}

// checkedWrite is what a write needs beside itself once nothing is wrong with it.
type checkedWrite struct {
	values []value
	// names are those of the rows it points at or links to, by table and id.
	names map[string]map[string]string
	files fileMoves
}

// check refuses at once everything that is wrong with a write, whose values bring has locked. held is the
// record being changed.
func (s *Store) check(ctx context.Context, c Caller, e Entity, w Write, held holding) (checkedWrite, error) {
	wrong := w.wrong.clone()
	var err error
	checked := checkedWrite{}
	if checked.names, err = s.named(ctx, c, w.points(e), false); err != nil {
		return checkedWrite{}, err
	}
	for _, column := range e.refs {
		if id := w.Refs[column]; id != nil {
			checked.demand(&wrong, refTargets[column], *id)
		}
	}
	for _, link := range e.links {
		checked.demand(&wrong, link, w.Links[link.argument]...)
	}
	checked.values = w.values(e, w.fields, held, &wrong)
	if err := s.refuseTaken(ctx, c, e, w, checked.values, held, &wrong); err != nil {
		return checkedWrite{}, err
	}
	if checked.files, err = s.moves(ctx, c, e, w, held, checked.values, &wrong); err != nil {
		return checkedWrite{}, err
	}
	return checked, wrong.err()
}

// demand refuses ids that name none of the target's rows.
func (w checkedWrite) demand(wrong *refusals, to target, ids ...string) {
	for _, id := range ids {
		switch _, there := w.names[to.table][id]; {
		case there:
		case to.table == usersTable:
			wrong.add(to.argument, to.label, "non è una persona del CRM: gli id sono quelli di who-ami-tool.")
		default:
			wrong.add(to.argument, to.label, "non esiste o è stato cancellato.") //nolint:misspell // Italian.
		}
	}
}

// points are the ids a write names, by the table they are in.
func (w Write) points(e Entity) map[string][]string {
	points := map[string][]string{}
	for _, column := range e.refs {
		if id := w.Refs[column]; id != nil {
			points[refTargets[column].table] = append(points[refTargets[column].table], *id)
		}
	}
	for _, link := range e.links {
		points[link.table] = append(points[link.table], w.Links[link.argument]...)
	}
	return points
}

// named reads the names of rows by their ids: the live records of the workspace, and its people with the
// account that owns it. With gone, for what a history says was there, the deleted records and whoever has
// left are read too.
func (s *Store) named(ctx context.Context, c Caller, points map[string][]string, gone bool) (map[string]map[string]string, error) {
	names := map[string]map[string]string{}
	q := &statement{}
	var parts []string
	for _, table := range slices.Sorted(maps.Keys(points)) {
		// Anything else would be cut to the length of an id.
		ids := slices.DeleteFunc(slices.Clone(points[table]), func(id string) bool { return !isID(id) })
		if len(ids) == 0 {
			continue
		}
		names[table] = map[string]string{}
		column, there := "name", ""
		if table != usersTable {
			column = entityOfTable(table).name
		}
		switch {
		case table == usersTable && !gone:
			workspace := q.arg(c.WorkspaceID)
			there = " AND (EXISTS (SELECT 1 FROM workspace_user m WHERE m.user_id = r.id AND m.workspace_id = " + workspace +
				") OR EXISTS (SELECT 1 FROM workspaces w WHERE w.user_id = r.id AND w.id = " + workspace + "))"
		case table != usersTable && gone:
			there = " AND r.workspace_id = " + q.arg(c.WorkspaceID)
		case table != usersTable:
			there = " AND " + q.live("r", table, c.WorkspaceID)
		}
		parts = append(parts, "SELECT '"+table+"' AS of, r.id::text AS id, r."+column+" AS name FROM "+table+" r WHERE r.id = ANY ("+q.arg(ids)+"::char(26)[])"+there)
	}
	if len(parts) == 0 {
		return names, nil
	}
	read, err := s.query(ctx, strings.Join(parts, " UNION ALL "), q.args)
	if err != nil {
		return nil, fmt.Errorf("read the rows a write names: %w", err)
	}
	for _, row := range read {
		names[row["of"].(string)][row["id"].(string)] = row["name"].(string)
	}
	return names, nil
}

// addValues writes a row for every field in use, those without a value too, as Relaticle does as soon as a
// write has custom fields.
func (s *Store) addValues(ctx context.Context, c Caller, e Entity, id string, values []value) error {
	if len(values) == 0 {
		return nil
	}
	rows := make([][]any, len(values))
	for i, v := range values {
		k := v.kept
		rows[i] = []any{
			crmdb.NewID(), c.WorkspaceID, e.Type, id, v.field.ID, k.StringValue, k.TextValue, k.BooleanValue,
			k.IntegerValue, k.FloatValue, k.DateValue, k.DatetimeValue, k.JsonValue,
		}
	}
	_, err := s.db.CopyFrom(ctx, pgx.Identifier{"custom_field_values"}, []string{
		"id", "tenant_id", "entity_type", "entity_id", "custom_field_id", stringColumn, textColumn, booleanColumn,
		integerColumn, floatColumn, dateColumn, datetimeColumn, jsonColumn,
	}, pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("write the custom values: %w", err)
	}
	return nil
}

// code is what the history calls the rows of a link.
func (t target) code() string {
	if t.table == usersTable {
		return "assignees"
	}
	return t.table
}

// addLinks links the record to the rows of one target.
func (s *Store) addLinks(ctx context.Context, e Entity, id string, to target, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	table, columns, morph := e.Type+"_user", []string{e.Type + "_id", "user_id"}, []any{}
	if to.table != usersTable {
		able := e.Type + "able"
		table, columns, morph = able+"s", []string{e.Type + "_id", able + "_type", able + "_id"}, []any{entityOfTable(to.table).Type}
	}
	rows := make([][]any, len(ids))
	for i, one := range ids {
		rows[i] = append(append([]any{id}, morph...), one)
	}
	if _, err := s.db.CopyFrom(ctx, pgx.Identifier{table}, columns, pgx.CopyFromRows(rows)); err != nil {
		return fmt.Errorf("write the links to %s: %w", to.table, err)
	}
	return nil
}

// makeTags makes an option of each tag nobody has used yet. Those of one write have one rank, after all the
// others.
func (s *Store) makeTags(ctx context.Context, c Caller, values []value, held holding, now pgtype.Timestamp) error {
	var ids, fields, tags []string
	for _, tag := range newTags(values, held) {
		ids, fields, tags = append(ids, crmdb.NewID()), append(fields, tag.field.ID), append(tags, tag.value)
	}
	if len(ids) == 0 {
		return nil
	}
	_, err := s.db.Exec(ctx, `INSERT INTO custom_field_options (id, tenant_id, custom_field_id, name, sort_order, created_at, updated_at)
		SELECT n.id, $1, n.field, n.name, (SELECT coalesce(max(o.sort_order), 0) + 1 FROM custom_field_options o WHERE o.custom_field_id = n.field), $2, $2
		  FROM unnest($3::text[], $4::text[], $5::text[]) n (id, field, name)`, c.WorkspaceID, now, ids, fields, tags)
	if err != nil {
		return fmt.Errorf("write the new tags: %w", err)
	}
	return nil
}
