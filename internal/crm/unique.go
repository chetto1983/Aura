package crm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

// claim is a value of a field that no other write may bring at the same moment.
type claim struct {
	field field
	value string
}

// claim locks the values of the write that belong to one record only and its new tags, then refuses the
// first that a live record has, and takes for a new tag the one somebody made meanwhile. A lock before the
// look is what keeps two writes at once from both finding nothing.
func (s *Store) claim(ctx context.Context, c Caller, e Entity, values []value, wrong *refusals) error {
	var claims []claim
	for _, v := range values {
		if v.field.Unique {
			for _, one := range v.list() {
				claims = append(claims, claim{v.field, one})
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
	if err := s.refuseTaken(ctx, c, e, claims, wrong); err != nil {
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
// never wait for each other. Letter case does not count, as Postgres folds it.
func (s *Store) lockValues(ctx context.Context, e Entity, claims []claim) error {
	fields, values := columnsOf(claims)
	_, err := s.db.Exec(ctx, `SELECT pg_advisory_xact_lock(l.key) FROM (
		SELECT DISTINCT hashtextextended('aura-crm value ' || $1 || ' ' || v.field || ' ' || lower(v.value), 0) AS key
		  FROM unnest($2::text[], $3::text[]) v (field, value) ORDER BY key) l`, e.Type, fields, values)
	if err != nil {
		return fmt.Errorf("lock the values: %w", err)
	}
	return nil
}

// refuseTaken refuses the values that a live record has, in any letters, and says which record by its name.
func (s *Store) refuseTaken(ctx context.Context, c Caller, e Entity, claims []claim, wrong *refusals) error {
	if len(claims) == 0 {
		return nil
	}
	fields, values := columnsOf(claims)
	q := &statement{}
	read, err := s.query(ctx, "SELECT DISTINCT ON (a.place) a.place, r."+e.name+" AS holder FROM custom_field_values v JOIN "+e.Table+
		" r ON r.id = v.entity_id AND "+q.live("r", e.Table, c.WorkspaceID)+
		" CROSS JOIN LATERAL json_array_elements_text("+asList("v.json_value")+") x (value)"+
		" JOIN unnest("+q.arg(fields)+"::text[], "+q.arg(values)+"::text[]) WITH ORDINALITY a (field, value, place)"+
		" ON a.field = v.custom_field_id AND lower(a.value) = lower(x.value)"+
		" WHERE v.tenant_id = "+q.arg(c.WorkspaceID)+" AND v.entity_type = "+q.arg(e.Type)+
		" ORDER BY a.place, r.created_at, r.id", q.args)
	if err != nil {
		return fmt.Errorf("look for the values on other records: %w", err)
	}
	for _, row := range read {
		taken := claims[row["place"].(int64)-1]
		wrong.add(customFieldsArgument+"."+taken.field.Code, taken.field.Name, "%s è già di %s.", short(taken.value), row["holder"])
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
				tags = append(tags, claim{v.field, tag})
			}
		}
	}
	return tags
}
