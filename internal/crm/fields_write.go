package crm

// What an administrator does to the fields of a kind of record, in the rows Relaticle keeps and with the
// lines it writes about them (testdata/relaticle/scenarios/settings-*).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/text/unicode/norm"

	"github.com/chetto1983/aura/internal/crm/crmdb"
)

// The kinds of subject the history of the settings is about.
const (
	fieldSubject  = "custom_field"
	optionSubject = "custom_field_option"
)

// entityLabels are what people call each kind of record.
var entityLabels = map[string]string{"company": "Aziende", "people": "Persone", "opportunity": "Opportunità"}

// settingLine is a line of the history about a field or an option.
func (s *Store) settingLine(c Caller, o Origin, subject, id, event string, record map[string]any) save {
	line := save{caller: c, origin: o, entity: Entity{Type: subject}, id: id, at: s.now()}
	line.add(event, record)
	return line
}

// fieldRow is a field as it is kept, held so that nobody else changes it.
type fieldRow struct {
	ID, Name, Code, Type string
	Active, System       bool
	Settings             json.RawMessage
}

// holdField locks the field of that column and value to the end of the transaction. Every write of a record
// shares the lock of its kind's fields, so none is being made while this one is held.
func (s *Store) holdField(ctx context.Context, c Caller, e Entity, column, value, strength string) (fieldRow, error) {
	var f fieldRow
	err := s.db.QueryRow(ctx, "SELECT f.id, f.name, f.code, f.type, f.active, f.system_defined, f.settings FROM custom_fields f"+
		" WHERE f.tenant_id = $1 AND f.entity_type = $2 AND "+column+" = $3 "+strength, c.WorkspaceID, e.Type, value).
		Scan(&f.ID, &f.Name, &f.Code, &f.Type, &f.Active, &f.System, &f.Settings)
	if errors.Is(err, pgx.ErrNoRows) {
		return fieldRow{}, ErrNotFound
	}
	if err != nil {
		return fieldRow{}, fmt.Errorf("lock the field: %w", err)
	}
	return f, nil
}

// namedField is the name of a field, which may be a hidden one, and what orders it.
type namedField struct {
	ID, Code, Name string
	Order          int64
}

// namesOfFields holds, to the end of the transaction, the right to name a field of the kind, and reads the
// names taken: two that look at once would both find one free.
func (s *Store) namesOfFields(ctx context.Context, c Caller, e Entity) ([]namedField, error) {
	if _, err := s.db.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('aura-crm fields ' || $1 || ' ' || $2, 0))",
		c.WorkspaceID, e.Type); err != nil {
		return nil, fmt.Errorf("lock the fields' names: %w", err)
	}
	rows, err := s.db.Query(ctx, "SELECT id, code, name, coalesce(sort_order, 0) FROM custom_fields WHERE tenant_id = $1 AND entity_type = $2",
		c.WorkspaceID, e.Type)
	if err != nil {
		return nil, fmt.Errorf("read the fields' names: %w", err)
	}
	fields, err := pgx.CollectRows(rows, pgx.RowToStructByPos[namedField])
	if err != nil {
		return nil, fmt.Errorf("read the fields' names: %w", err)
	}
	return fields, nil
}

// refuseName refuses a name that another field of the kind has, in any letters.
func refuseName(wrong *refusals, e Entity, fields []namedField, name, but string) {
	if slices.ContainsFunc(fields, func(f namedField) bool { return f.ID != but && folded(f.Name) == folded(name) }) {
		wrong.add("name", "Nome", "esiste già un campo %q in %s.", short(name), entityLabels[e.Type])
	}
}

// CreateField adds a field to a kind of record. Only an administrator may.
func (s *Store) CreateField(ctx context.Context, c Caller, o Origin, e Entity, f NewField) (FieldSetting, error) {
	if c.Role != RoleAdmin {
		return FieldSetting{}, ErrNotAdmin
	}
	id := crmdb.NewID()
	var made FieldSetting
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		inside := s.in(tx)
		fields, err := inside.namesOfFields(ctx, c, e)
		if err != nil {
			return err
		}
		wrong := f.wrong.clone()
		refuseName(&wrong, e, fields, f.name, "")
		if len(fields) >= fieldsPerEntity {
			wrong.add("entity", "Campi", "%s ha già %d campi, il massimo.", entityLabels[e.Type], fieldsPerEntity)
		}
		if err := wrong.err(); err != nil {
			return err
		}
		if err := inside.insertField(ctx, c, o, e, id, f, fields); err != nil {
			return err
		}
		made, err = inside.fieldSetting(ctx, c, e, id)
		return err
	})
	if err != nil {
		return FieldSetting{}, err
	}
	return made, nil
}

func (s *Store) insertField(ctx context.Context, c Caller, o Origin, e Entity, id string, f NewField, fields []namedField) error {
	var last int64
	for _, one := range fields {
		last = max(last, one.Order)
	}
	additional := any([]any{})
	if f.kind == currencyType {
		additional = currencySettings(defaultCurrency, nil)
	}
	settings := map[string]any{
		"visible_in_list": true, "list_toggleable_hidden": false, "visible_in_view": true, "searchable": false,
		"encrypted": false, "enable_option_colors": false, "allow_multiple": false, "max_values": 1,
		"unique_per_entity_type": false, "additional": additional,
	}
	written, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	now := s.now()
	if _, err := s.db.Exec(ctx, `INSERT INTO custom_fields (id, tenant_id, code, name, type, entity_type, sort_order, active, system_defined,
		settings, created_at, updated_at) VALUES ($1, $2, $3, $4, $5, $6, $7, true, false, $8::json, $9, $9)`,
		id, c.WorkspaceID, fieldCode(f.name, fields), f.name, f.kind, e.Type, last+1, string(written), now); err != nil {
		return fmt.Errorf("add the field: %w", err)
	}
	lines := []save{s.settingLine(c, o, fieldSubject, id, "created",
		map[string]any{"attributes": map[string]any{"active": true, "name": f.name, "settings": settings}})}
	added := make([]optionRow, len(f.options))
	for i, name := range f.options {
		added[i] = optionRow{ID: crmdb.NewID(), Name: name, Order: int64(i), Settings: optionSettings(nil, "", "")}
		lines = append(lines, s.optionCreated(c, o, added[i]))
	}
	if err := s.insertOptions(ctx, c, id, added, now); err != nil {
		return err
	}
	return s.addHistory(ctx, lines...)
}

// specialLetters are those that taking the accents away does not turn into Latin ones.
var specialLetters = strings.NewReplacer("€", "eur", "@", " at ", "ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "đ", "d", "ł", "l", "-", " ", "_", " ")

// fieldCode is the name a field has for the agent: the words of its name, without accents or signs.
func fieldCode(name string, taken []namedField) string {
	plain := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		case unicode.IsSpace(r):
			return ' '
		}
		return -1
	}, norm.NFD.String(specialLetters.Replace(strings.ToLower(name))))
	base := strings.Join(strings.Fields(plain), "_")
	// A name of signs alone still makes a field that a write can name.
	if base == "" {
		base = "campo"
	}
	code := base
	for i := 1; slices.ContainsFunc(taken, func(f namedField) bool { return f.Code == code }); i++ {
		code = base + "_" + strconv.Itoa(i)
	}
	return code
}

// fieldSetting is one field as the settings show it.
func (s *Store) fieldSetting(ctx context.Context, c Caller, e Entity, id string) (FieldSetting, error) {
	fields, err := s.Fields(ctx, c, e)
	if err != nil {
		return FieldSetting{}, err
	}
	i := slices.IndexFunc(fields, func(f FieldSetting) bool { return f.ID == id })
	if i < 0 {
		return FieldSetting{}, ErrNotFound
	}
	return fields[i], nil
}

// ChangeField renames, hides or shows a field, or sets the currency of one of amounts.
func (s *Store) ChangeField(ctx context.Context, c Caller, o Origin, e Entity, id string, f FieldChange) (FieldSetting, error) {
	if !isID(id) {
		return FieldSetting{}, ErrNotFound
	}
	var made FieldSetting
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		inside := s.in(tx)
		fields, err := inside.namesOfFields(ctx, c, e)
		if err != nil {
			return err
		}
		held, err := inside.holdField(ctx, c, e, "f.id", id, "FOR NO KEY UPDATE")
		if err != nil {
			return err
		}
		if c.Role != RoleAdmin {
			return ErrNotAdmin
		}
		if err := f.refusedOn(e, held, fields); err != nil {
			return err
		}
		if err := inside.changeField(ctx, c, o, held, f); err != nil {
			return err
		}
		made, err = inside.fieldSetting(ctx, c, e, id)
		return err
	})
	if err != nil {
		return FieldSetting{}, err
	}
	return made, nil
}

// refusedOn is everything that is wrong with a change of this field.
func (f FieldChange) refusedOn(e Entity, held fieldRow, fields []namedField) error {
	wrong := f.wrong.clone()
	if held.System && (f.name != nil || f.active != nil && !*f.active) {
		wrong.add("system", held.Name, "è un campo di sistema: tiene il suo nome e non si può nascondere.")
	}
	if f.currency != nil && held.Type != currencyType {
		wrong.add("currency", held.Name, "non è un campo di importi, non ha una valuta.")
	}
	if f.name != nil {
		refuseName(&wrong, e, fields, *f.name, held.ID)
	}
	return wrong.err()
}

// changeField writes what differs, and nothing when nothing does.
func (s *Store) changeField(ctx context.Context, c Caller, o Origin, held fieldRow, f FieldChange) error {
	before, after := map[string]any{}, map[string]any{}
	name, active, settings := held.Name, held.Active, held.Settings
	if f.name != nil && *f.name != name {
		before["name"], after["name"], name = name, *f.name, *f.name
	}
	if f.active != nil && *f.active != active {
		before["active"], after["active"], active = active, *f.active, *f.active
	}
	if f.currency != nil {
		changed, err := withCurrency(settings, *f.currency)
		if err != nil {
			return fmt.Errorf("read the settings of the field: %w", err)
		}
		if changed != nil {
			before["settings"], after["settings"], settings = held.Settings, changed, changed
		}
	}
	if len(after) == 0 {
		return nil
	}
	if _, err := s.db.Exec(ctx, "UPDATE custom_fields SET name = $2, active = $3, settings = $4::json, updated_at = $5 WHERE id = $1",
		held.ID, name, active, string(settings), s.now()); err != nil {
		return fmt.Errorf("change the field: %w", err)
	}
	return s.addHistory(ctx, s.settingLine(c, o, fieldSubject, held.ID, "updated", map[string]any{"attributes": after, "old": before}))
}

// withCurrency is the settings with that currency, nil when they have it already.
func withCurrency(settings json.RawMessage, code string) (json.RawMessage, error) {
	read := map[string]json.RawMessage{}
	if err := json.Unmarshal(settings, &read); err != nil {
		return nil, err
	}
	var kept struct {
		Code string `json:"currency_code"`
	}
	// PHP writes `additional` with nothing in it as a list, which names none.
	if json.Unmarshal(read["additional"], &kept) == nil && kept.Code == code {
		return nil, nil
	}
	additional, err := json.Marshal(currencySettings(code, read["additional"]))
	if err != nil {
		return nil, err
	}
	read["additional"] = additional
	return json.Marshal(read)
}

// DeleteField deletes a field with its options and every record's value. A shown one that records hold a
// value of stays, and so does one the CRM itself works with.
func (s *Store) DeleteField(ctx context.Context, c Caller, o Origin, e Entity, id string) error {
	if !isID(id) {
		return ErrNotFound
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		inside := s.in(tx)
		held, err := inside.holdField(ctx, c, e, "f.id", id, "FOR UPDATE")
		if err != nil {
			return err
		}
		if c.Role != RoleAdmin {
			return ErrNotAdmin
		}
		if held.System {
			return &InputError{fmt.Sprintf("%s: è un campo di sistema e non si può eliminare.", held.Name)}
		}
		if held.Active {
			var used pgtype.Bool
			// A deleted record's value counts too: it comes back with the record.
			err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM custom_field_values WHERE tenant_id = $1 AND custom_field_id = $2 AND
				(string_value <> '' OR text_value <> '' OR boolean_value IS NOT NULL OR integer_value IS NOT NULL OR float_value IS NOT NULL
				OR date_value IS NOT NULL OR datetime_value IS NOT NULL OR json_value::text <> '[]'))`, c.WorkspaceID, id).Scan(&used)
			if err != nil {
				return fmt.Errorf("look for values of the field: %w", err)
			}
			if used.Bool {
				return &InputError{fmt.Sprintf("%s: alcuni record hanno un valore. Nascondi prima il campo, poi eliminalo.", held.Name)}
			}
		}
		for _, statement := range []string{
			"DELETE FROM custom_field_values WHERE tenant_id = $1 AND custom_field_id = $2",
			"DELETE FROM custom_field_options WHERE tenant_id = $1 AND custom_field_id = $2",
			"DELETE FROM custom_fields WHERE tenant_id = $1 AND id = $2",
		} {
			if _, err := tx.Exec(ctx, statement, c.WorkspaceID, id); err != nil {
				return fmt.Errorf("delete the field: %w", err)
			}
		}
		return inside.addHistory(ctx, inside.settingLine(c, o, fieldSubject, id, "deleted",
			map[string]any{"old": map[string]any{"active": held.Active, "name": held.Name, "settings": held.Settings}}))
	})
}
