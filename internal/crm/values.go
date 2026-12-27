package crm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// momentLayout is how an answer writes a moment. Columns without a zone hold UTC.
const momentLayout = "2006-01-02T15:04:05.000000Z"

func moment(t time.Time) string { return t.UTC().Format(momentLayout) }

// choice is a value with what a person reads for it.
type choice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// addCustomFields puts its custom_fields in every record, with one query for all of them. A record
// with no value at all answers {}; one with any answers every field in use, the empty ones too.
func (s *Store) addCustomFields(ctx context.Context, workspaceID string, fields customFields, records []*row) error {
	if len(records) == 0 {
		return nil
	}
	ids := make([]string, len(records))
	for i, record := range records {
		ids[i] = record.id
	}
	values, err := s.queries.RecordValues(ctx, sqlc.RecordValuesParams{WorkspaceID: pgtype.Text{String: workspaceID, Valid: true}, Ids: ids})
	if err != nil {
		return fmt.Errorf("read the custom values: %w", err)
	}
	stored := map[[2]string]map[string]sqlc.RecordValuesRow{}
	for _, value := range values {
		of := [2]string{value.EntityType, value.EntityID}
		if stored[of] == nil {
			stored[of] = map[string]sqlc.RecordValuesRow{}
		}
		stored[of][value.CustomFieldID] = value
	}
	for _, record := range records {
		has := stored[[2]string{record.entity.Type, record.id}]
		answered := map[string]any{}
		if len(has) > 0 {
			for _, f := range fields[record.entity.Type] {
				value, err := f.value(has[f.ID])
				if err != nil {
					// Only a list can fail, and a filter takes it as empty too.
					s.leftOut(f.ID, err)
					value = []choice{}
				}
				answered[f.Code] = value
			}
		}
		record.attrs["custom_fields"] = answered
	}
	return nil
}

// value is what an answer says for this field, given the row that holds it, which is the zero row
// when there is none.
func (f field) value(stored sqlc.RecordValuesRow) (any, error) {
	column := fieldKinds[f.Type].column
	switch {
	case column == jsonColumn:
		return f.list(stored.JsonValue)
	case column == stringColumn && stored.StringValue.Valid:
		return choice{ID: stored.StringValue.String, Label: f.label(stored.StringValue.String)}, nil
	case f.Type == richType && stored.TextValue.Valid:
		return unescapeApostrophes(stored.TextValue.String), nil
	case column == textColumn && stored.TextValue.Valid:
		return stored.TextValue.String, nil
	case column == booleanColumn && stored.BooleanValue.Valid:
		return stored.BooleanValue.Bool, nil
	case column == integerColumn && stored.IntegerValue.Valid:
		return stored.IntegerValue.Int64, nil
	case column == floatColumn && stored.FloatValue.Valid:
		return stored.FloatValue.Float64, nil
	case column == dateColumn && stored.DateValue.Valid:
		return moment(stored.DateValue.Time), nil
	case column == datetimeColumn && stored.DatetimeValue.Valid:
		return moment(stored.DatetimeValue.Time), nil
	}
	return nil, nil
}

// unescapeApostrophes answers rich text as Relaticle does: stored with `&#039;` for an apostrophe,
// read with the apostrophe itself. Only that: the recording shows `&amp;` in a link left as it is.
func unescapeApostrophes(html string) string { return strings.ReplaceAll(html, "&#039;", "'") }

// list reads a field of several values; none is an empty list.
func (f field) list(raw []byte) ([]choice, error) {
	var values []string
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &values); err != nil {
			return nil, err
		}
	}
	choices := make([]choice, len(values))
	for i, value := range values {
		choices[i] = choice{ID: value, Label: f.label(value)}
	}
	return choices, nil
}
