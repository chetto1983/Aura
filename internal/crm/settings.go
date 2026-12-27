package crm

// What the cockpit's "Impostazioni CRM" reads: the fields of each kind of record, the currencies a
// currency field may take, and the options of a choice with the records on each.

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/crm/crmdb/sqlc"
)

// FieldSetting is one custom field as the settings show it.
type FieldSetting struct {
	ID     string `json:"id"`
	Code   string `json:"code"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Active bool   `json:"active"`
	// System fields keep their name and are always shown.
	System bool `json:"system"`
	// Currency is null but on a currency field.
	Currency *string `json:"currency"`
}

// Currency is one a currency field may take.
type Currency struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Choices are the options of a choice field.
type Choices struct {
	// Colors says whether the field shows its options' colours.
	Colors bool `json:"colors"`
	// Encrypted says the field takes no descriptions, its options' names being ciphertext.
	Encrypted bool     `json:"encrypted"`
	Options   []Option `json:"options"`
}

// Option is one choice, with the live records on it.
type Option struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Color       *string `json:"color"`
	Description *string `json:"description"`
	Records     int     `json:"records"`
}

// defaultCurrency is a currency field's when it names none (compose.yaml gave Relaticle the same).
const defaultCurrency = "EUR"

const currencyType = "currency"

// The currencies some territory still pays in, as ICU names them in Italian: code, tab, name, in
// the order of the codes. Go's own x/text/currency has no names.
//
//go:embed currencies.tsv
var currencyTable string

// Fields answers every field of a kind of record, hidden ones included, in the order people see them.
func (s *Store) Fields(ctx context.Context, c Caller, e Entity) ([]FieldSetting, error) {
	rows, err := s.queries.FieldSettings(ctx, sqlc.FieldSettingsParams{
		WorkspaceID: pgtype.Text{String: c.WorkspaceID, Valid: true}, EntityType: e.Type,
	})
	if err != nil {
		return nil, fmt.Errorf("read the field settings: %w", err)
	}
	fields := make([]FieldSetting, len(rows))
	for i, row := range rows {
		fields[i] = FieldSetting{ID: row.ID, Code: row.Code, Name: row.Name, Type: row.Type, Active: row.Active, System: row.SystemDefined}
		if row.Type == currencyType {
			code := s.currencyOf(row.ID, row.Settings)
			fields[i].Currency = &code
		}
	}
	return fields, nil
}

func (s *Store) currencyOf(id string, settings []byte) string {
	// PHP writes `additional` with nothing in it as a list.
	var read struct{ Additional json.RawMessage }
	s.readSettings(id, settings, &read)
	var additional struct {
		Code string `json:"currency_code"`
	}
	if bytes.HasPrefix(read.Additional, []byte("{")) {
		s.readSettings(id, read.Additional, &additional)
	}
	if additional.Code == "" {
		return defaultCurrency
	}
	return additional.Code
}

// Currencies are those the settings offer: the ones in use in the world, and any of these fields
// already has, by its code if it has no name here.
func Currencies(fields []FieldSetting) []Currency {
	var currencies []Currency
	for line := range strings.Lines(currencyTable) {
		code, name, _ := strings.Cut(strings.TrimRight(line, "\r\n"), "\t")
		currencies = append(currencies, Currency{Code: code, Name: name})
	}
	for _, f := range fields {
		if f.Currency == nil {
			continue
		}
		code := *f.Currency
		if !slices.ContainsFunc(currencies, func(c Currency) bool { return c.Code == code }) {
			currencies = append(currencies, Currency{Code: code, Name: code})
		}
	}
	slices.SortFunc(currencies, func(a, b Currency) int { return strings.Compare(a.Code, b.Code) })
	return currencies
}

// Stages are the options of the deals' `stage`: the columns of the pipeline.
func (s *Store) Stages(ctx context.Context, c Caller) (Choices, error) {
	e, _ := EntityOf("opportunity")
	return s.choices(ctx, c, e, "f.code", "stage")
}

// FieldOptions are the options of a field of a kind of record, a hidden one too; ErrNotFound when
// that kind has no such field. A field without choices has none.
func (s *Store) FieldOptions(ctx context.Context, c Caller, e Entity, fieldID string) (Choices, error) {
	if !isID(fieldID) {
		return Choices{}, ErrNotFound
	}
	return s.choices(ctx, c, e, "f.id", fieldID)
}

// choices reads the field whose column holds value, then its options in the order people see them,
// each with the live records of e that hold it: one statement for each.
func (s *Store) choices(ctx context.Context, c Caller, e Entity, column, value string) (Choices, error) {
	q := &statement{}
	var id string
	var settings []byte
	err := s.pool.QueryRow(ctx, "SELECT f.id, f.settings FROM custom_fields f WHERE f.tenant_id = "+q.arg(c.WorkspaceID)+
		" AND f.entity_type = "+q.arg(e.Type)+" AND "+column+" = "+q.arg(value), q.args...).Scan(&id, &settings)
	if errors.Is(err, pgx.ErrNoRows) {
		return Choices{}, ErrNotFound
	}
	if err != nil {
		return Choices{}, fmt.Errorf("read the field: %w", err)
	}
	var read struct {
		Colors    bool `json:"enable_option_colors"`
		Encrypted bool `json:"encrypted"`
	}
	s.readSettings(id, settings, &read)
	answered := Choices{Colors: read.Colors, Encrypted: read.Encrypted, Options: []Option{}}

	q = &statement{}
	workspace, field := q.arg(c.WorkspaceID), q.arg(id)
	// What each live record holds of the field: its one choice, or each of its list once.
	holding := " FROM custom_field_values v JOIN " + e.Table + " r ON r.id = v.entity_id AND " +
		q.live("r", e.Table, c.WorkspaceID)
	of := " WHERE v.tenant_id = " + workspace + " AND v.entity_type = " + q.arg(e.Type) + " AND v.custom_field_id = " + field
	// A record has one value of a field, so only a list can name an option twice.
	held := "SELECT v.string_value AS option, r.id" + holding + of +
		" UNION ALL SELECT DISTINCT x.value, r.id" + holding + " CROSS JOIN LATERAL json_array_elements_text(" + asList("v.json_value") + ") x (value)" + of
	found, err := s.pool.Query(ctx, "SELECT o.id, o.name, o.settings, count(h.id) FROM custom_field_options o LEFT JOIN ("+held+
		") h ON h.option = o.id WHERE o.tenant_id = "+workspace+" AND o.custom_field_id = "+field+
		" GROUP BY o.id ORDER BY o.sort_order, o.id DESC", q.args...)
	if err != nil {
		return Choices{}, fmt.Errorf("read the options: %w", err)
	}
	var one Option
	var name pgtype.Text
	_, err = pgx.ForEachRow(found, []any{&one.ID, &name, &settings, &one.Records}, func() error {
		var read struct{ Color, Description string }
		s.readSettings(one.ID, settings, &read)
		one.Name, one.Color, one.Description = name.String, orNull(read.Color), orNull(read.Description)
		answered.Options = append(answered.Options, one)
		return nil
	})
	if err != nil {
		return Choices{}, fmt.Errorf("read the options: %w", err)
	}
	return answered, nil
}

func orNull(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}
