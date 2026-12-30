package crm

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// locked are the columns of a record a change is made to, as they are while nobody else can change it.
type locked struct {
	id, name string
	// refs are the columns that point at another row; a nil one points at none.
	refs map[string]*string
}

// onRecord makes one change to a record that is there, whole or not at all, and answers it as Get does.
// The record's row is held until the end: the changes of two people to one record are made one after the
// other, and each sees what the one before it left. What the write brings is locked before the row.
func (s *Store) onRecord(ctx context.Context, c Caller, e Entity, id string, include []string, w Write,
	change func(inside *Store, own locked, w Write) error) (Record, error) {
	if !isID(id) {
		return Record{}, ErrNotFound
	}
	var made Record
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		inside := s.in(tx)
		w, err := inside.bring(ctx, c, e, w)
		if err != nil {
			return err
		}
		own, err := inside.lock(ctx, c, e, id)
		if err != nil {
			return err
		}
		if err := change(inside, own, w); err != nil {
			return err
		}
		made, err = inside.Get(ctx, c, e, id, include)
		return err
	})
	if err != nil {
		return Record{}, err
	}
	return made, nil
}

// lock holds the row of a live record. It leaves free the key, which a row that points at the record needs.
func (s *Store) lock(ctx context.Context, c Caller, e Entity, id string) (locked, error) {
	q := &statement{}
	columns := append([]string{e.name}, e.refs...)
	read, err := s.query(ctx, "SELECT r."+strings.Join(columns, ", r.")+" FROM "+e.Table+" r WHERE r.id = "+q.arg(id)+
		" AND "+q.live("r", e.Table, c.WorkspaceID)+" FOR NO KEY UPDATE", q.args)
	if err != nil {
		return locked{}, fmt.Errorf("lock the %s: %w", e.Type, err)
	}
	if len(read) == 0 {
		return locked{}, ErrNotFound
	}
	own := locked{id: id, refs: map[string]*string{}}
	own.name, _ = read[0][e.name].(string)
	for _, column := range e.refs {
		if other, there := read[0][column].(string); there {
			own.refs[column] = &other
		}
	}
	return own, nil
}

// Update changes what the write brings of a record that is there, and answers it as Get does. What it
// brings as it already is changes nothing: a call sent again leaves no second line in the history.
func (s *Store) Update(ctx context.Context, c Caller, o Origin, e Entity, id string, w Write) (Record, error) {
	w, err := s.prepare(ctx, c, e, w)
	if err != nil {
		return Record{}, err
	}
	if w, err = s.restating(ctx, c, e, id, w); err != nil {
		return Record{}, err
	}
	return s.onRecord(ctx, c, e, id, nil, w, func(inside *Store, own locked, w Write) error {
		return inside.update(ctx, c, o, e, own, w)
	})
}

// changes is what a write would change in a record.
type changes struct {
	// columns are the record's own, by name, with what each is to hold.
	columns map[string]any
	// altered are the custom fields whose row changes; missing those that have no row yet.
	altered, missing []value
	links            []relinking
}

func (s *Store) update(ctx context.Context, c Caller, o Origin, e Entity, own locked, w Write) error {
	held := holding{id: own.id}
	var err error
	if w.Custom != nil {
		if held.values, err = s.valuesOf(ctx, c, e, own.id); err != nil {
			return err
		}
	}
	checked, err := s.check(ctx, c, e, w, held)
	if err != nil {
		return err
	}
	found := changes{columns: map[string]any{}}
	saved := save{caller: c, origin: o, entity: e, id: own.id, at: s.now()}
	if w.Name != nil && *w.Name != own.name {
		found.columns[e.name] = *w.Name
		saved.add("updated", map[string]any{"attributes": map[string]any{e.name: *w.Name}, "old": map[string]any{e.name: own.name}})
	}
	if err := s.changedRefs(ctx, c, e, own, w, checked, &found, &saved); err != nil {
		return err
	}
	changedValues(w, held, checked.values, &found, &saved)
	if len(w.Links) > 0 {
		current, err := s.linksOf(ctx, e, own.id)
		if err != nil {
			return err
		}
		for _, link := range e.links {
			if wanted, sent := w.Links[link.argument]; sent {
				found.links = append(found.links, relinking{link, without(current[link.table], wanted), without(wanted, current[link.table])})
			}
		}
	}
	if err := s.write(ctx, c, e, held, found, saved); err != nil {
		return err
	}
	if err := s.moveFiles(ctx, c, saved, checked.files); err != nil {
		return err
	}
	if err := s.relink(ctx, c, e, &saved, found.links, checked.names); err != nil {
		return err
	}
	return s.addHistory(ctx, saved)
}

// changedRefs notes the columns that are to point elsewhere, with a line that names both rows.
func (s *Store) changedRefs(ctx context.Context, c Caller, e Entity, own locked, w Write, checked checkedWrite, found *changes, saved *save) error {
	var altered []string
	before := map[string][]string{}
	for _, column := range e.refs {
		to, sent := w.Refs[column]
		was := own.refs[column]
		if !sent || (to == nil && was == nil) || (to != nil && was != nil && *to == *was) {
			continue
		}
		altered = append(altered, column)
		found.columns[column] = to
		if was != nil {
			before[refTargets[column].table] = append(before[refTargets[column].table], *was)
		}
	}
	names, err := s.named(ctx, c, before, true)
	if err != nil {
		return err
	}
	side := func(table string, id *string, names map[string]map[string]string) loggedValue {
		if id == nil {
			return none
		}
		return logged(*id, names[table][*id])
	}
	for _, column := range altered {
		to := refTargets[column]
		saved.change(strings.TrimSuffix(column, "_id"), to.told(), "relation",
			side(to.table, own.refs[column], names), side(to.table, w.Refs[column], checked.names))
	}
	return nil
}

// changedValues notes the custom fields the write brings otherwise than they are kept. A field whose row
// changes from nothing to nothing, as an empty text to none, has no line.
func changedValues(w Write, held holding, values []value, found *changes, saved *save) {
	for _, v := range values {
		if _, sent := w.Custom[v.field.Code]; !sent {
			continue
		}
		before := held.value(v.field)
		if before.same(v, w.formatted[v.field.Code]) {
			continue
		}
		found.altered = append(found.altered, v)
		// Relaticle writes no line for a no that is taken away either.
		if !v.empty() || !before.empty() && before.kept.BooleanValue != (pgtype.Bool{Valid: true}) {
			saved.change(v.field.Code, v.field.Name, v.field.Type, before.logged(), v.logged())
		}
	}
	if len(found.altered) == 0 {
		return
	}
	// As a create does, a change of custom fields leaves a row for every field in use.
	found.altered = slices.DeleteFunc(found.altered, func(v value) bool { _, has := held.values[v.field.ID]; return !has })
	for _, v := range values {
		if _, has := held.values[v.field.ID]; !has {
			found.missing = append(found.missing, v)
		}
	}
}

// write saves the record's own columns and custom values. Its moment of change moves with either of them,
// and not with its links.
func (s *Store) write(ctx context.Context, c Caller, e Entity, held holding, found changes, saved save) error {
	if len(found.columns)+len(found.altered)+len(found.missing) == 0 {
		return nil
	}
	if err := s.makeTags(ctx, c, append(slices.Clone(found.altered), found.missing...), held, saved.at); err != nil {
		return err
	}
	q := &statement{}
	sets := []string{"updated_at = " + q.arg(saved.at)}
	for _, column := range append([]string{e.name}, e.refs...) {
		if to, altered := found.columns[column]; altered {
			sets = append(sets, column+" = "+q.arg(to))
		}
	}
	if _, err := s.db.Exec(ctx, "UPDATE "+e.Table+" SET "+strings.Join(sets, ", ")+" WHERE id = "+q.arg(held.id), q.args...); err != nil {
		return fmt.Errorf("change the %s: %w", e.Type, err)
	}
	if err := s.setValues(ctx, c, e, held.id, found.altered); err != nil {
		return err
	}
	return s.addValues(ctx, c, e, held.id, found.missing)
}

// setValues writes over the rows of the fields, all in one statement.
func (s *Store) setValues(ctx context.Context, c Caller, e Entity, id string, values []value) error {
	if len(values) == 0 {
		return nil
	}
	var (
		fields                                     []string
		texts, strs, jsons                         []any
		booleans, integers, floats, dates, moments []any
	)
	for _, v := range values {
		k := v.kept
		var list any
		if k.JsonValue != nil {
			list = string(k.JsonValue)
		}
		fields = append(fields, v.field.ID)
		strs, texts, jsons = append(strs, k.StringValue), append(texts, k.TextValue), append(jsons, list)
		booleans, integers, floats = append(booleans, k.BooleanValue), append(integers, k.IntegerValue), append(floats, k.FloatValue)
		dates, moments = append(dates, k.DateValue), append(moments, k.DatetimeValue)
	}
	_, err := s.db.Exec(ctx, `UPDATE custom_field_values v SET `+stringColumn+` = n.s, `+textColumn+` = n.t, `+booleanColumn+` = n.b,
		`+integerColumn+` = n.i, `+floatColumn+` = n.f, `+dateColumn+` = n.d, `+datetimeColumn+` = n.m, `+jsonColumn+` = n.j::json
		FROM unnest($4::text[], $5::text[], $6::text[], $7::bool[], $8::int8[], $9::float8[], $10::date[], $11::timestamp[], $12::text[])
		  n (field, s, t, b, i, f, d, m, j)
		WHERE v.tenant_id = $1 AND v.entity_type = $2 AND v.entity_id = $3 AND v.custom_field_id = n.field`,
		c.WorkspaceID, e.Type, id, fields, strs, texts, booleans, integers, floats, dates, moments, jsons)
	if err != nil {
		return fmt.Errorf("write the custom values: %w", err)
	}
	return nil
}

// holding is the record a write changes and the values it has, both zero for a new one.
type holding struct {
	id string
	// values are the record's rows of custom_field_values, by field.
	values map[string]sqlc.RecordValuesRow
}

func (h holding) value(f field) value { return value{f, h.values[f.ID]} }

func (s *Store) valuesOf(ctx context.Context, c Caller, e Entity, id string) (map[string]sqlc.RecordValuesRow, error) {
	read, err := s.queries.RecordValues(ctx, sqlc.RecordValuesParams{WorkspaceID: pgtype.Text{String: c.WorkspaceID, Valid: true}, Ids: []string{id}})
	if err != nil {
		return nil, fmt.Errorf("read the custom values: %w", err)
	}
	values := map[string]sqlc.RecordValuesRow{}
	for _, row := range read {
		if row.EntityType == e.Type {
			values[row.CustomFieldID] = row
		}
	}
	return values, nil
}

// same tells whether what a write brings, other, is what is kept already: another order or other letters
// are not. A rich text kept by another writer is the same when text, converted before the transaction,
// says that ours would keep it so.
func (v value) same(other value, text formatted) bool {
	a, b := v.kept, other.kept
	switch fieldKinds[v.field.Type].column {
	case stringColumn:
		return a.StringValue == b.StringValue
	case textColumn:
		if a.TextValue == b.TextValue {
			return true
		}
		return v.field.Type == richType && a.TextValue.Valid && b.TextValue.Valid && text.restates(a.TextValue.String, b.TextValue.String)
	case booleanColumn:
		return a.BooleanValue == b.BooleanValue
	case integerColumn:
		return a.IntegerValue == b.IntegerValue
	case floatColumn:
		return a.FloatValue == b.FloatValue
	case dateColumn:
		return a.DateValue.Valid == b.DateValue.Valid && a.DateValue.Time.Equal(b.DateValue.Time)
	case datetimeColumn:
		return a.DatetimeValue.Valid == b.DatetimeValue.Valid && a.DatetimeValue.Time.Equal(b.DatetimeValue.Time)
	case jsonColumn:
		if a.JsonValue == nil || b.JsonValue == nil {
			return a.JsonValue == nil && b.JsonValue == nil
		}
		kept, unread := listed(a.JsonValue)
		brought, err := listed(b.JsonValue)
		return unread == nil && err == nil && slices.Equal(kept, brought)
	}
	return true // a field of a kind that cannot be written
}
