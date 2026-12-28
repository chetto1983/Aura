package crm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// claim is a value of a field that no other write may bring at the same moment.
type claim struct {
	field field
	value string
	// shown is what a person reads for it.
	shown string
}

// unique tells a field whose values belong to one record only. The mark means nothing for a yes or for
// formatted text.
func (f field) unique() bool {
	return f.Unique && f.Type != richType && fieldKinds[f.Type].column != booleanColumn
}

// claims are the values that no other record may have: each of a list, or the one there is. A text of
// blanks alone says nothing.
func (v value) claims() []claim {
	var claims []claim
	for _, one := range v.list() {
		claims = append(claims, claim{v.field, one, v.field.label(one)})
	}
	if v.empty() || claims != nil {
		return claims
	}
	kept := v.logged()
	one := claim{v.field, fmt.Sprint(opened(kept.Value)), strings.TrimSpace(fmt.Sprint(kept.Label))}
	if strings.TrimSpace(one.value) == "" {
		return nil
	}
	return []claim{one}
}

// unedged writes a text as unique ones are compared, letter case and the blanks at its edges aside. Postgres
// writes both sides, and the lock too, so that they are folded in one way.
func unedged(value string) string {
	return lower("btrim(" + value + `, E' \t\n\r\x0b\f\u00a0')`)
}

// sameKept is whether the row v of custom_field_values holds the value of the claim a.
var sameKept = "CASE a.kept" +
	" WHEN '" + jsonColumn + "' THEN EXISTS (SELECT 1 FROM json_array_elements_text(" + asList("v."+jsonColumn) + ") x (value) WHERE " + unedged("x.value") + " = " + unedged("a.value") + ")" +
	" WHEN '" + textColumn + "' THEN " + unedged("v."+textColumn) + " = " + unedged("a.value") +
	sameTyped(stringColumn, "text") + sameTyped(integerColumn, "bigint") +
	sameTyped(floatColumn, "float8") + sameTyped(dateColumn, "date") + sameTyped(datetimeColumn, "timestamp") + " END"

func sameTyped(column, kind string) string {
	return " WHEN '" + column + "' THEN v." + column + " = a.value::" + kind
}

// claim locks the values of the write that belong to one record only and its new tags, then refuses the
// first that a live record has, and takes for a new tag the one somebody made meanwhile. A lock before the
// look is what keeps two writes at once from both finding nothing. What the record holds already is not
// looked at: a pair that is there stays until somebody touches it.
func (s *Store) claim(ctx context.Context, c Caller, e Entity, values []value, held holding, wrong *refusals) error {
	var claims []claim
	for _, v := range values {
		if !v.field.unique() {
			continue
		}
		had := held.value(v.field).claims()
		for _, one := range v.claims() {
			if !slices.ContainsFunc(had, func(kept claim) bool { return kept.value == one.value }) {
				claims = append(claims, one)
			}
		}
	}
	tags := newTags(values)
	if len(claims)+len(tags) == 0 {
		return nil
	}
	if err := s.lockValues(ctx, e, append(slices.Clone(claims), tags...)); err != nil {
		return err
	}
	if err := s.refuseTaken(ctx, c, e, claims, held.id, wrong); err != nil {
		return err
	}
	if len(tags) == 0 {
		return nil
	}
	fields, err := s.fields(ctx, c.WorkspaceID)
	if err != nil {
		return err
	}
	for i := range values {
		if values[i].field.Type != tagsType {
			continue
		}
		values[i].field = fields.coded(e.Type, values[i].field.Code)
		if list := values[i].list(); len(list) > 0 {
			for j, tag := range list {
				if known := values[i].field.called(tag); known.Name != "" {
					list[j] = known.Name
				}
			}
			if values[i].kept.JsonValue, err = json.Marshal(list); err != nil {
				return err
			}
		}
	}
	return nil
}

// lockValues holds values of fields to the end of the transaction. Every write that may bring one takes it
// here: the locks of one call are taken in one order, whatever the order of the values, so that two calls
// never wait for each other.
func (s *Store) lockValues(ctx context.Context, e Entity, claims []claim) error {
	fields, values := columnsOf(claims)
	_, err := s.db.Exec(ctx, `SELECT pg_advisory_xact_lock(l.key) FROM (
		SELECT DISTINCT hashtextextended('aura-crm value ' || $1 || ' ' || v.field || ' ' || `+unedged("v.value")+`, 0) AS key
		  FROM unnest($2::text[], $3::text[]) v (field, value) ORDER BY key) l`, e.Type, fields, values)
	if err != nil {
		return fmt.Errorf("lock the values: %w", err)
	}
	return nil
}

// refuseTaken refuses the values that a live record has, own aside, and says which record by its name.
func (s *Store) refuseTaken(ctx context.Context, c Caller, e Entity, claims []claim, own string, wrong *refusals) error {
	if len(claims) == 0 {
		return nil
	}
	fields, values := columnsOf(claims)
	columns := make([]string, len(claims))
	for i, one := range claims {
		columns[i] = fieldKinds[one.field.Type].column
	}
	q := &statement{}
	read, err := s.query(ctx, "SELECT DISTINCT ON (a.place) a.place, r."+e.name+" AS holder FROM custom_field_values v JOIN "+e.Table+
		" r ON r.id = v.entity_id AND r.id <> "+q.arg(own)+" AND "+q.live("r", e.Table, c.WorkspaceID)+
		" JOIN unnest("+q.arg(fields)+"::text[], "+q.arg(values)+"::text[], "+q.arg(columns)+"::text[]) WITH ORDINALITY a (field, value, kept, place)"+
		" ON a.field = v.custom_field_id AND "+sameKept+
		" WHERE v.tenant_id = "+q.arg(c.WorkspaceID)+" AND v.entity_type = "+q.arg(e.Type)+
		" ORDER BY a.place, r.created_at, r.id", q.args)
	if err != nil {
		return fmt.Errorf("look for the values on other records: %w", err)
	}
	for _, row := range read {
		taken := claims[row["place"].(int64)-1]
		wrong.add(customFieldsArgument+"."+taken.field.Code, taken.field.Name, "%s è già di %s.", short(taken.shown), row["holder"])
	}
	return nil
}

func columnsOf(claims []claim) (fields, values []string) {
	for _, one := range claims {
		fields, values = append(fields, one.field.ID), append(values, one.value)
	}
	return fields, values
}

// newTags are the tags among the values that are no option of their field yet.
func newTags(values []value) []claim {
	var tags []claim
	for _, v := range values {
		if v.field.Type != tagsType {
			continue
		}
		for _, tag := range v.list() {
			if v.field.called(tag).ID == "" {
				tags = append(tags, claim{v.field, tag, tag})
			}
		}
	}
	return tags
}
