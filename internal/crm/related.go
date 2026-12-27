package crm

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
)

// relatedLimit is how many rows of a list a record is answered with.
const relatedLimit = 25

// flat is a related record inside another: its id beside its attributes, which are completed later
// with the custom fields.
func flat(r *row) map[string]any {
	r.attrs["id"] = r.id
	return r.attrs
}

// related puts the related rows asked in the records, and answers those that are records themselves,
// for their custom fields. The single ones of all the records come from one query per table; a list
// is read for one record only. columns are what the records' own query read.
func (s *Store) related(ctx context.Context, c Caller, records []Record, columns []map[string]any, asked []included) ([]*row, error) {
	var nested []*row
	for table, relations := range singles(asked) {
		found, others, err := s.byID(ctx, c, table, pointedAt(columns, relations))
		if err != nil {
			return nil, fmt.Errorf("read the related %s: %w", table, err)
		}
		nested = append(nested, others...)
		for i := range records {
			for _, rel := range relations {
				id, _ := columns[i][rel.column].(string)
				if one, ok := found[id]; ok {
					records[i].Relations[rel.include] = one
				} else {
					records[i].Relations[rel.include] = nil
				}
			}
		}
	}
	for _, one := range asked {
		if !one.rows || !one.relation.many() {
			continue
		}
		for i := range records {
			others, err := s.newest(ctx, c, &records[i], one.relation)
			if err != nil {
				return nil, fmt.Errorf("read the record's %s: %w", one.relation.include, err)
			}
			nested = append(nested, others...)
		}
	}
	return nested, nil
}

// singles are the relations to one row asked, by the table they lead to.
func singles(asked []included) map[string][]relation {
	tables := map[string][]relation{}
	for _, one := range asked {
		rel := one.relation
		known := slices.ContainsFunc(tables[rel.table], func(r relation) bool { return r.include == rel.include })
		if one.rows && !rel.many() && !known {
			tables[rel.table] = append(tables[rel.table], rel)
		}
	}
	return tables
}

func pointedAt(columns []map[string]any, relations []relation) []string {
	ids := map[string]bool{}
	for _, record := range columns {
		for _, rel := range relations {
			if id, ok := record[rel.column].(string); ok {
				ids[id] = true
			}
		}
	}
	return slices.Collect(maps.Keys(ids))
}

// byID reads people or records of one table: each as it is answered, by id, and the records apart.
func (s *Store) byID(ctx context.Context, c Caller, table string, ids []string) (map[string]map[string]any, []*row, error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	q := &statement{}
	selected := userColumns
	var e *Entity
	if table != usersTable {
		e = entityOfTable(table)
		selected = columns(e, "t")
	}
	read, err := s.query(ctx, "SELECT "+selected+" FROM "+table+" t WHERE t.id = ANY ("+q.arg(ids)+") AND "+
		q.live("t", table, c.WorkspaceID), q.args)
	if err != nil {
		return nil, nil, err
	}
	found := map[string]map[string]any{}
	answered, records := asAnswered(e, read)
	for i, one := range answered {
		id, _ := read[i]["id"].(string)
		found[id] = one
	}
	return found, records, nil
}

// asAnswered turns the rows of a related table into what an answer holds; e is nil for people.
func asAnswered(e *Entity, read []map[string]any) ([]map[string]any, []*row) {
	answered := make([]map[string]any, len(read))
	var records []*row
	for i, columns := range read {
		if e == nil {
			answered[i] = columns
			continue
		}
		one := asRow(e, columns)
		records = append(records, one)
		answered[i] = flat(one)
	}
	return answered, records
}

// newest puts in the record the newest rows of a list and says how many there are.
func (s *Store) newest(ctx context.Context, c Caller, record *Record, rel relation) ([]*row, error) {
	q := &statement{}
	// People of one second come the last made first, records of one second the first made first:
	// what the recording shows of each.
	selected, order := userColumns, "t.created_at DESC NULLS LAST, t.id DESC"
	var e *Entity
	if rel.table != usersTable {
		e = entityOfTable(rel.table)
		selected, order = columns(e, "t"), "t.created_at DESC NULLS LAST, t.id"
	}
	read, err := s.query(ctx, "SELECT "+selected+", count(*) OVER () AS total FROM "+rel.table+" t JOIN "+record.Type+
		" r ON "+rel.match+" WHERE r.id = "+q.arg(record.ID)+" AND "+q.live("t", rel.table, c.WorkspaceID)+
		" ORDER BY "+order+" LIMIT "+strconv.Itoa(relatedLimit), q.args)
	if err != nil {
		return nil, err
	}
	total := 0
	for _, columns := range read {
		all, _ := columns["total"].(int64)
		total = int(all)
		delete(columns, "total")
	}
	list, records := asAnswered(e, read)
	record.Relations[rel.include] = list
	if record.Truncation == nil {
		record.Truncation = map[string]Truncation{}
	}
	record.Truncation[rel.include] = Truncation{Returned: len(list), Total: total, Truncated: total > len(list)}
	return records, nil
}
