package crm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// field is one custom field in use.
type field struct {
	ID, Code, Name, Type string
	Required             bool
	// Options are in the order people see them.
	Options []option
}

type option struct{ ID, Name, Description string }

// The columns of custom_field_values. The one of jsonColumn holds a list of strings.
const (
	stringColumn   = "string_value"
	textColumn     = "text_value"
	booleanColumn  = "boolean_value"
	integerColumn  = "integer_value"
	floatColumn    = "float_value"
	dateColumn     = "date_value"
	datetimeColumn = "datetime_value"
	jsonColumn     = "json_value"
)

// fieldKind is what a custom field's type means: where its value is kept, how the schema describes
// it and whether a list can be sorted by it.
type fieldKind struct {
	column   string
	sortable bool
	// choice values are option ids.
	choice      bool
	inputFormat string
	example     any
}

var (
	choiceOne  = fieldKind{column: stringColumn, sortable: true, choice: true, inputFormat: "option label or option ID", example: "In progress"}
	choiceMany = fieldKind{column: jsonColumn, choice: true, inputFormat: "array of option labels or IDs", example: []string{"Enterprise", "EU"}}
	switched   = fieldKind{column: booleanColumn, sortable: true, inputFormat: "boolean", example: true}
)

var fieldKinds = map[string]fieldKind{
	"text":           {column: textColumn, sortable: true, inputFormat: "string", example: "Acme renewal"},
	"textarea":       {column: textColumn, inputFormat: "string", example: "Acme renewal"},
	richType:         {column: textColumn, inputFormat: "markdown, or HTML when the value starts with <; stored and returned as HTML", example: "## Notes\n- first call done"},
	"color-picker":   {column: textColumn, inputFormat: "hex color string", example: "#0A80EA"},
	"number":         {column: integerColumn, sortable: true, inputFormat: "numeric value", example: 42},
	"currency":       {column: floatColumn, sortable: true, inputFormat: "numeric value (amount)", example: 15000},
	"date":           {column: dateColumn, sortable: true, inputFormat: "ISO 8601 date", example: "2026-09-10"},
	"date-time":      {column: datetimeColumn, sortable: true, inputFormat: "ISO 8601 datetime string; an offset is converted to UTC", example: "2025-01-15T10:30:00Z"},
	"toggle":         switched,
	"checkbox":       switched,
	"select":         choiceOne,
	"radio":          choiceOne,
	"toggle-buttons": choiceOne,
	"multi-select":   choiceMany,
	"checkbox-list":  choiceMany,
	"tags-input":     {column: jsonColumn, inputFormat: "array of arbitrary string values", example: []string{"priority", "customer"}},
	"email":          {column: jsonColumn, inputFormat: "array of email strings", example: []string{"user@example.com"}},
	"phone":          {column: jsonColumn, inputFormat: "array of phone strings", example: []string{"+1234567890"}},
	"link":           {column: jsonColumn, inputFormat: "array of URL strings", example: []string{"https://example.com"}},
	"domain":         {column: jsonColumn, inputFormat: "array of domain strings; a URL is reduced to its host", example: []string{"example.com"}},
}

// richType is the type of a field of formatted text.
const richType = "rich-editor"

// customFields are the fields in use, by the type of the record they belong to, in the order people
// see them. They are read once per call.
type customFields map[string][]field

func (s *Store) fields(ctx context.Context, workspaceID string) (customFields, error) {
	rows, err := s.queries.WorkspaceFields(ctx, pgtype.Text{String: workspaceID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("read the custom fields: %w", err)
	}
	return readFields(rows)
}

// readFields folds the rows, one per option, into fields.
func readFields(rows []sqlc.WorkspaceFieldsRow) (customFields, error) {
	fields := customFields{}
	for _, row := range rows {
		of := fields[row.EntityType]
		if len(of) == 0 || of[len(of)-1].ID != row.ID {
			required, err := isRequired(row.ValidationRules)
			if err != nil {
				return nil, fmt.Errorf("the rules of field %s: %w", row.Code, err)
			}
			of = append(of, field{ID: row.ID, Code: row.Code, Name: row.Name, Type: row.Type, Required: required})
			fields[row.EntityType] = of
		}
		if !row.OptionID.Valid {
			continue
		}
		description, err := optionDescription(row.OptionSettings)
		if err != nil {
			return nil, fmt.Errorf("the settings of option %s: %w", row.OptionID.String, err)
		}
		last := &of[len(of)-1]
		last.Options = append(last.Options, option{ID: row.OptionID.String, Name: row.OptionName.String, Description: description})
	}
	return fields, nil
}

func isRequired(rules []byte) (bool, error) {
	type rule struct{ Name string }
	var read []rule
	if len(rules) == 0 {
		return false, nil
	}
	if err := json.Unmarshal(rules, &read); err != nil {
		return false, err
	}
	return slices.ContainsFunc(read, func(r rule) bool { return r.Name == "required" }), nil
}

func optionDescription(settings []byte) (string, error) {
	var read struct{ Description string }
	if len(settings) == 0 {
		return "", nil
	}
	err := json.Unmarshal(settings, &read)
	return read.Description, err
}

// label is what an option is called. A value whose option was deleted by hand is called by itself.
func (f field) label(value string) string {
	for _, o := range f.Options {
		if o.ID == value {
			return o.Name
		}
	}
	return value
}
