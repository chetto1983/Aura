package crm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/chetto1983/aura/internal/crm/crmdb"
)

// Record is one record as it is answered.
type Record struct {
	ID, Type string
	// Attributes are its columns, the counts asked and custom_fields.
	Attributes map[string]any
	URL        string
	// Relations are the related rows asked, by the name they were asked with: one, none or a list.
	Relations map[string]any
	// Truncation says, for each list in Relations, how much of it is there.
	Truncation map[string]Truncation
}

// Truncation is how much of a relation an answer holds.
type Truncation struct {
	Returned  int  `json:"returned"`
	Total     int  `json:"total"`
	Truncated bool `json:"truncated"`
}

// MarshalJSON writes the relations beside the record's own names.
func (r Record) MarshalJSON() ([]byte, error) {
	answered := map[string]any{"id": r.ID, "type": r.Type, "attributes": r.Attributes, "url": r.URL}
	maps.Copy(answered, r.Relations)
	return PlainJSON(answered)
}

// PlainJSON is the JSON of an answer with `<`, `>` and `&` as themselves. json.Marshal writes six bytes for each,
// for a JSON inside a page, which this never is: a list of formatted texts would be twice as long, and a link
// in them could not be found by who looks for one.
func PlainJSON(value any) ([]byte, error) {
	var written bytes.Buffer
	encoder := json.NewEncoder(&written)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(written.Bytes(), []byte("\n")), nil
}

// Get answers one record with what was asked beside it. A name in include that means nothing is
// ignored, as Relaticle does.
func (s *Store) Get(ctx context.Context, c Caller, e Entity, id string, include []string) (Record, error) {
	if !isID(id) {
		return Record{}, ErrNotFound
	}
	var asked []included
	for _, name := range include {
		if one, ok := e.include(name, true); ok {
			asked = alsoAsked(asked, one)
		}
	}
	fields, err := s.fields(ctx, c.WorkspaceID)
	if err != nil {
		return Record{}, err
	}
	q := &statement{}
	sql := "SELECT " + ownColumns(&e) + q.counts(c.WorkspaceID, asked) + " FROM " + e.Table +
		" r WHERE r.id = " + q.arg(id) + " AND " + q.live("r", e.Table, c.WorkspaceID)
	read, err := s.query(ctx, sql, q.args)
	if err != nil {
		return Record{}, fmt.Errorf("read the %s: %w", e.Type, err)
	}
	if len(read) == 0 {
		return Record{}, ErrNotFound
	}
	records, err := s.answer(ctx, c, &e, fields, read, asked)
	if err != nil {
		return Record{}, err
	}
	return records[0], nil
}

// isID tells the shape of a record's id, so that nothing else reaches the database.
func isID(id string) bool {
	return len(id) == 26 && strings.Trim(id, "0123456789abcdefghijklmnopqrstuvwxyz") == ""
}

// answer turns the rows of e into records with their custom fields, their URL and the related rows
// asked: one query per table of single rows and per list, one for all the custom values.
func (s *Store) answer(ctx context.Context, c Caller, e *Entity, fields customFields, read []map[string]any, asked []included) ([]Record, error) {
	rows := make([]*row, len(read))
	records := make([]Record, len(read))
	for i, columns := range read {
		rows[i] = asRow(e, columns)
		delete(rows[i].attrs, "creator_id")
		records[i] = Record{ID: rows[i].id, Type: e.Table, Attributes: rows[i].attrs, URL: s.url(e, rows[i].id), Relations: map[string]any{}}
	}
	nested, err := s.related(ctx, c, records, read, asked)
	if err != nil {
		return nil, err
	}
	if err := s.addCustomFields(ctx, c.WorkspaceID, fields, append(rows, nested...)); err != nil {
		return nil, err
	}
	return records, nil
}

// url is where the record is read on a screen.
func (s *Store) url(e *Entity, id string) string {
	base := s.options.BaseURL + "/app/" + crmdb.WorkspaceSlug + "/" + e.Table
	switch e.Table {
	case "tasks":
		return base + "?task=" + id
	case "notes":
		return base + "?tableAction=edit&tableActionRecord=" + id
	}
	return base + "/" + id
}
