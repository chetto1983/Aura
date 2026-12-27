package crm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// momentLayout is how an answer writes a moment. Columns without a zone hold UTC.
const momentLayout = "2006-01-02T15:04:05.000000Z"

func moment(t time.Time) string { return t.UTC().Format(momentLayout) }

// Why a value that is there is not answered.
var (
	errEncrypted = errors.New("it is encrypted")
	errNotFinite = errors.New("it is not a finite number")
)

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
				// What cannot be answered comes with what is answered in its place.
				value, err := f.value(has[f.ID])
				if err != nil {
					s.leftOut(f.ID, err)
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
	case f.Encrypted:
		// What is kept is ciphertext, which is for nobody to read.
		if stored.CustomFieldID == "" {
			return nil, nil
		}
		return nil, errEncrypted
	case column == jsonColumn:
		return f.list(stored.JsonValue)
	case column == stringColumn && stored.StringValue.Valid:
		return choice{ID: stored.StringValue.String, Label: f.label(stored.StringValue.String)}, nil
	case f.Type == richType && stored.TextValue.Valid:
		return answeredHTML(stored.TextValue.String), nil
	case column == textColumn && stored.TextValue.Valid:
		return stored.TextValue.String, nil
	case column == booleanColumn && stored.BooleanValue.Valid:
		return stored.BooleanValue.Bool, nil
	case column == integerColumn && stored.IntegerValue.Valid:
		return stored.IntegerValue.Int64, nil
	case column == floatColumn && stored.FloatValue.Valid:
		// JSON writes neither NaN nor an infinity.
		if math.IsNaN(stored.FloatValue.Float64) || math.IsInf(stored.FloatValue.Float64, 0) {
			return nil, errNotFinite
		}
		return stored.FloatValue.Float64, nil
	case column == dateColumn && stored.DateValue.Valid:
		return moment(stored.DateValue.Time), nil
	case column == datetimeColumn && stored.DatetimeValue.Valid:
		return moment(stored.DatetimeValue.Time), nil
	}
	return nil, nil
}

// answeredHTML writes rich text as Relaticle answers it: an apostrophe is stored `&#039;` and read as
// itself, a hard blank the other way round. The recording shows `&amp;` left as it is.
func answeredHTML(stored string) string {
	return tagOrQuote.ReplaceAllStringFunc(answeredMarks.Replace(stored), func(found string) string {
		if found == "&quot;" {
			return `"`
		}
		return found
	})
}

var (
	answeredMarks = strings.NewReplacer("&#039;", "'", "\u00a0", "&nbsp;")
	// A quote is written out only between the tags: inside one it would end the attribute it stands in.
	tagOrQuote = regexp.MustCompile(`<(?:"[^"]*"|'[^']*'|[^"'>])*>|&quot;`)
)

// list reads a field of several values; none is an empty list, and so is one that cannot be read, as
// a filter takes it.
func (f field) list(raw []byte) ([]choice, error) {
	var values []string
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &values); err != nil {
			return []choice{}, err
		}
	}
	choices := make([]choice, len(values))
	for i, value := range values {
		choices[i] = choice{ID: value, Label: f.label(value)}
	}
	return choices, nil
}
