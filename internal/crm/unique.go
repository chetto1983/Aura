package crm

import (
	"context"
	"fmt"
	"math"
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

// mostClaims is how many values one write may lock. Postgres keeps the locks of everybody in one table of a
// few thousand, and a write that filled it would stop the others. Values the record holds already count too:
// they are locked with the rest.
const mostClaims = 200

// bring locks, to the end of the transaction, what the write brings that no other may bring meanwhile: the
// values that belong to one record only, the one an upsert is matched on, and the new tags. A lock before the
// look is what keeps two writes at once from both finding nothing.
//
// A write of custom fields, or of a value matched on, first shares the lock of its kind's fields, so that no field or option goes away
// under it, and reads them again: what it was checked against before the transaction may have changed.
//
// Every write does it first, and before it holds the row of a record: locks taken in one
// order by everybody are never waited for in a circle. So it cannot ask what the record holds already, and
// locks that too. A tag that somebody made meanwhile is an option in the fields of the write it answers.
func (s *Store) bring(ctx context.Context, c Caller, e Entity, w Write) (Write, error) {
	// An empty custom_fields brings none, yet a new record gets a row for every field.
	brings := w.Custom != nil || w.matched.value != ""
	if brings {
		if err := s.shareFields(ctx, c, e); err != nil {
			return Write{}, err
		}
	}
	// Claimed by the fields as read before the transaction: one made or changed since is not claimed here.
	// The read cannot just move up, as the one below must come after the locks on the tags.
	claims, tags := w.brought()
	if len(claims)+len(tags) > mostClaims {
		return Write{}, &InputError{fmt.Sprintf("Troppi valori in una volta: tra etichette nuove e valori che sono di un record solo se ne salvano al massimo %d.", mostClaims)}
	}
	if len(claims)+len(tags) > 0 {
		if err := s.lockValues(ctx, e, append(claims, tags...)); err != nil {
			return Write{}, err
		}
	}
	if !brings {
		return w, nil
	}
	// Read after the locks: a field, an option or a tag may have changed since the look before the transaction.
	fields, err := s.fields(ctx, c.WorkspaceID)
	if err != nil {
		return Write{}, err
	}
	w.fields = fields[e.Type]
	return w, nil
}

// shareFields holds the fields of the kind as they are to the end of the transaction.
func (s *Store) shareFields(ctx context.Context, c Caller, e Entity) error {
	if _, err := s.db.Exec(ctx, "SELECT id FROM custom_fields WHERE tenant_id = $1 AND entity_type = $2 ORDER BY id FOR SHARE",
		c.WorkspaceID, e.Type); err != nil {
		return fmt.Errorf("lock the custom fields: %w", err)
	}
	return nil
}

// brought are the values of the write that belong to one record only, and its new tags. A value that cannot
// be read is left out: the write is refused for it. A list may be longer than its field takes, since the
// record may hold as many.
func (w Write) brought() (claims, tags []claim) {
	if w.matched.value != "" {
		claims = append(claims, w.matched)
	}
	for _, f := range w.fields {
		raw, named := w.Custom[f.Code]
		if !named || !f.unique() && f.Type != tagsType {
			continue
		}
		kept, err := f.keep(raw, false, math.MaxInt)
		if err != nil {
			continue
		}
		one := value{f, kept}
		if f.unique() {
			claims = append(claims, one.claims()...)
		}
		tags = append(tags, newTags([]value{one}, holding{})...)
	}
	return claims, tags
}

// lockValues holds values of fields to the end of the transaction, in one order whatever that of the values.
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

// refuseTaken refuses the values that another live record has, and says which by its name. What the record
// holds already is not looked at: a pair that is there stays until somebody touches it. Nor is the value an
// upsert was matched on, which no other has.
func (s *Store) refuseTaken(ctx context.Context, c Caller, e Entity, w Write, brought []value, held holding, wrong *refusals) error {
	var claims []claim
	for _, v := range brought {
		if !v.field.unique() {
			continue
		}
		had := held.value(v.field).claims()
		for _, one := range v.claims() {
			known := func(kept claim) bool { return kept.field.ID == one.field.ID && kept.value == one.value }
			if !known(w.matched) && !slices.ContainsFunc(had, known) {
				claims = append(claims, one)
			}
		}
	}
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
		" r ON r.id = v.entity_id AND r.id <> "+q.arg(held.id)+" AND "+q.live("r", e.Table, c.WorkspaceID)+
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

// newTags are the tags among the values that are no option of their field yet. One that the record holds
// all the same, as Relaticle left some, stays as it is.
func newTags(values []value, held holding) []claim {
	var tags []claim
	for _, v := range values {
		if v.field.Type != tagsType {
			continue
		}
		had := held.value(v.field).list()
		for _, tag := range v.list() {
			if v.field.called(tag).ID == "" && !slices.Contains(had, tag) {
				tags = append(tags, claim{v.field, tag, tag})
			}
		}
	}
	return tags
}
