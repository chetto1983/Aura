package crm

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// field is one custom field in use.
type field struct {
	ID, Code, Name, Type string
	Required             bool
	// Encrypted values are kept as ciphertext, which nothing can be compared with.
	Encrypted bool
	// Unique values are on one record only. Several is whether a field of addresses or numbers takes more
	// than one, and Most how many.
	Unique, Several bool
	Most            int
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
	// example is nil for a choice, whose example is one of the field's own options.
	example any
}

var (
	choiceOne  = fieldKind{column: stringColumn, sortable: true, choice: true, inputFormat: "an option's label or id"}
	choiceMany = fieldKind{column: jsonColumn, choice: true, inputFormat: "a list of option labels or ids"}
	switched   = fieldKind{column: booleanColumn, sortable: true, inputFormat: "true or false", example: true}
)

var fieldKinds = map[string]fieldKind{
	"text":           {column: textColumn, sortable: true, inputFormat: "text", example: "Acme renewal"},
	"textarea":       {column: textColumn, inputFormat: "text", example: "Acme renewal"},
	richType:         {column: textColumn, inputFormat: "Markdown, or HTML when it starts with <; answered as HTML", example: "## Notes\n- first call done"},
	"color-picker":   {column: textColumn, inputFormat: "a hexadecimal colour", example: "#0A80EA"},
	"number":         {column: integerColumn, sortable: true, inputFormat: "a whole number", example: 42},
	"currency":       {column: floatColumn, sortable: true, inputFormat: "an amount, without its currency", example: 15000},
	"date":           {column: dateColumn, sortable: true, inputFormat: "a day, YYYY-MM-DD", example: "2026-09-10"},
	"date-time":      {column: datetimeColumn, sortable: true, inputFormat: "an ISO 8601 moment, in UTC unless it has an offset", example: "2025-01-15T10:30:00Z"},
	"toggle":         switched,
	"checkbox":       switched,
	"select":         choiceOne,
	"radio":          choiceOne,
	"toggle-buttons": choiceOne,
	"multi-select":   choiceMany,
	"checkbox-list":  choiceMany,
	tagsType:         {column: jsonColumn, inputFormat: "a list of words of your own", example: []string{"priority", "customer"}},
	"email":          {column: jsonColumn, inputFormat: "a list of email addresses", example: []string{"user@example.com"}},
	"phone":          {column: jsonColumn, inputFormat: "a list of phone numbers, one without a country code being Italian", example: []string{"+390212345678"}},
	"link":           {column: jsonColumn, inputFormat: "a list of web addresses", example: []string{"https://example.com"}},
	"domain":         {column: jsonColumn, inputFormat: "a list of domains; of a web address only the host is kept", example: []string{"example.com"}},
}

// richType is the type of a field of formatted text.
const richType = "rich-editor"

// tagsType is the type of a field of words, each of which becomes an option the first time it is used.
const tagsType = "tags-input"

// customFields are the fields in use, by the type of the record they belong to, in the order people
// see them. They are read once per call.
type customFields map[string][]field

func (s *Store) fields(ctx context.Context, workspaceID string) (customFields, error) {
	rows, err := s.queries.WorkspaceFields(ctx, pgtype.Text{String: workspaceID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("read the custom fields: %w", err)
	}
	return s.readFields(rows), nil
}

// encrypted are the fields, hidden ones too, whose values are ciphertext: their ids by the type of
// their records and their code.
func (s *Store) encrypted(ctx context.Context, workspaceID string) (map[[2]string]string, error) {
	rows, err := s.queries.EncryptedFields(ctx, pgtype.Text{String: workspaceID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("read the encrypted fields: %w", err)
	}
	ids := make(map[[2]string]string, len(rows))
	for _, row := range rows {
		ids[[2]string{row.EntityType, row.Code}] = row.ID
	}
	return ids, nil
}

// readFields folds the rows, one per option, into fields.
func (s *Store) readFields(rows []sqlc.WorkspaceFieldsRow) customFields {
	fields := customFields{}
	for _, row := range rows {
		of := fields[row.EntityType]
		if len(of) == 0 || of[len(of)-1].ID != row.ID {
			var rules []struct{ Name string }
			s.readSettings(row.ID, row.ValidationRules, &rules)
			required := slices.ContainsFunc(rules, func(r struct{ Name string }) bool { return r.Name == "required" })
			var settings struct {
				Encrypted bool
				Unique    bool `json:"unique_per_entity_type"`
				Several   bool `json:"allow_multiple"`
				Most      int  `json:"max_values"`
			}
			s.readSettings(row.ID, row.FieldSettings, &settings)
			of = append(of, field{ID: row.ID, Code: row.Code, Name: row.Name, Type: row.Type, Required: required,
				Encrypted: settings.Encrypted, Unique: settings.Unique, Several: settings.Several, Most: settings.Most})
			fields[row.EntityType] = of
		}
		if !row.OptionID.Valid {
			continue
		}
		var settings struct{ Description string }
		s.readSettings(row.OptionID.String, row.OptionSettings, &settings)
		last := &of[len(of)-1]
		last.Options = append(last.Options, option{ID: row.OptionID.String, Name: row.OptionName.String, Description: settings.Description})
	}
	return fields
}

// readSettings reads the settings of the field or option id. In a shape we do not know they are as
// if there were none: they must not take every list of the entity down with them.
func (s *Store) readSettings(id string, raw []byte, into any) {
	// PHP writes an empty object as [].
	if len(raw) == 0 || string(raw) == "[]" {
		return
	}
	if err := json.Unmarshal(raw, into); err != nil {
		s.leftOut(id, err)
	}
}

// leftOut logs once that something of the field or option id cannot be read.
func (s *Store) leftOut(id string, err error) {
	if _, told := s.odd.LoadOrStore(id, true); !told {
		slog.Warn("crm: what a field holds cannot be read and is left out", "id", id, "error", err)
	}
}

// coded is the field of an entity with this code. When it is not in use it is the zero field, on whose
// empty id a join finds no value.
func (of customFields) coded(entity, code string) field {
	i := slices.IndexFunc(of[entity], func(f field) bool { return f.Code == code })
	if i < 0 {
		return field{}
	}
	return of[entity][i]
}

// goneOption is what a choice whose option was deleted is called: its id is for no person to read.
const goneOption = "Opzione eliminata"

// label is what a value of the field is called: an option by its name, a value of a list of words,
// addresses or numbers by itself.
func (f field) label(value string) string {
	for _, o := range f.Options {
		if o.ID == value {
			return o.Name
		}
	}
	// A choice emptied by hand holds "", which is no option's id and is answered as it is.
	if fieldKinds[f.Type].choice && isID(value) {
		return goneOption
	}
	return value
}
