package crm

// A choice field's whole new list of options, the deals' stages among them: renamed, reordered, added and
// removed, the records of a removed one moved, all or nothing.

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chetto1983/aura/internal/crm/crmdb"
)

// optionRow is an option as it is kept.
type optionRow struct {
	ID, Name string
	Order    int64
	Settings map[string]any
}

func (o optionRow) color() string       { text, _ := o.Settings["color"].(string); return text }
func (o optionRow) description() string { text, _ := o.Settings["description"].(string); return text }

// optionSettings is the settings of an option with this colour and description, empty for none, and
// whatever else it kept.
func optionSettings(kept map[string]any, color, description string) map[string]any {
	settings := map[string]any{"celebrate": nil}
	maps.Copy(settings, kept)
	orNil := func(text string) any {
		if text == "" {
			return nil
		}
		return text
	}
	settings["color"], settings["description"] = orNil(color), orNil(description)
	return settings
}

// SetStages changes the options of the deals' `stage`: the columns of the pipeline.
func (s *Store) SetStages(ctx context.Context, c Caller, o Origin, change OptionsChange) (Choices, error) {
	e, _ := EntityOf("opportunity")
	return s.setOptions(ctx, c, o, e, "f.code", "stage", change)
}

// SetOptions changes the options of a choice field.
func (s *Store) SetOptions(ctx context.Context, c Caller, o Origin, e Entity, fieldID string, change OptionsChange) (Choices, error) {
	if !isID(fieldID) {
		return Choices{}, ErrNotFound
	}
	return s.setOptions(ctx, c, o, e, "f.id", fieldID, change)
}

// setOptions holds the field first and then, in the order of their ids, the records it moves: two changes of
// one list are made one after the other (stale says what the second is told), and no record is written
// meanwhile.
func (s *Store) setOptions(ctx context.Context, c Caller, o Origin, e Entity, column, value string, change OptionsChange) (Choices, error) {
	var answered Choices
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		inside := s.in(tx)
		held, err := inside.holdField(ctx, c, e, column, value, "FOR NO KEY UPDATE")
		if err != nil {
			return err
		}
		if c.Role != RoleAdmin {
			return ErrNotAdmin
		}
		if err := change.wrong.err(); err != nil {
			return err
		}
		plan, err := inside.plan(ctx, c, held, change)
		if err != nil {
			return err
		}
		if err := inside.apply(ctx, c, o, e, held, plan); err != nil {
			return err
		}
		answered, err = inside.choices(ctx, c, e, "f.id", held.ID)
		return err
	})
	if err != nil {
		return Choices{}, err
	}
	return answered, nil
}

// optionsPlan is what a change does to the rows.
type optionsPlan struct {
	// wanted are the options as they are to be, in order; was those there are, by id.
	wanted []optionRow
	was    map[string]optionRow
	// removed are those that go, and replacements where their records go, empty for nowhere.
	removed      []optionRow
	replacements map[string]string
	// colors says that the field starts to show its options' colours.
	colors map[string]json.RawMessage
}

// plan checks the change against the options as they are now, held by nobody else.
func (s *Store) plan(ctx context.Context, c Caller, held fieldRow, change OptionsChange) (optionsPlan, error) {
	none := optionsPlan{}
	var settings struct{ Encrypted bool }
	s.readSettings(held.ID, held.Settings, &settings)
	switch {
	case !fieldKinds[held.Type].choice:
		return none, &InputError{fmt.Sprintf("%s: non è un campo a scelta, non ha opzioni.", held.Name)}
	case settings.Encrypted:
		return none, &InputError{fmt.Sprintf("%s: %s.", held.Name, errEncryptedIn)}
	}
	current, err := s.optionRows(ctx, c, held.ID)
	if err != nil {
		return none, err
	}
	p := optionsPlan{was: map[string]optionRow{}, replacements: change.replacements}
	for _, one := range current {
		p.was[one.ID] = one
	}
	if err := p.stale(held, change, current); err != nil {
		return none, err
	}
	enables, same := false, len(change.options) == len(current)
	for i, one := range change.options {
		was, there := p.was[one.id]
		color, description := was.color(), was.description()
		if one.color != nil {
			color, enables = *one.color, true
		}
		if one.description != nil {
			description = *one.description
		}
		row := optionRow{ID: one.id, Name: one.name, Order: int64(i + 1), Settings: was.Settings}
		changed := !there || color != was.color() || description != was.description()
		if changed {
			row.Settings = optionSettings(was.Settings, color, description)
		}
		if !there {
			row.ID = crmdb.NewID()
		}
		same = same && !changed && one.name == was.Name && current[i].ID == one.id
		p.wanted = append(p.wanted, row)
	}
	if err := p.turnOnColors(held, enables); err != nil {
		return none, err
	}
	if same && p.colors == nil && len(p.removed) == 0 {
		return none, &InputError{fmt.Sprintf("%s: nulla da modificare, ha già queste opzioni in quest'ordine.", held.Name)}
	}
	return p, nil
}

// stale refuses a change made from another list than the one there is: what it removes must be exactly what
// it leaves out, and each option it keeps must still be called what it was read as. The order is not
// compared, the request carrying no old one: of two new orders the last saved wins, and no option is lost (W69).
func (p *optionsPlan) stale(held fieldRow, change OptionsChange, current []optionRow) error {
	changed := &InputError{fmt.Sprintf("Le opzioni di %q sono cambiate mentre le modificavi: ricaricale e riprova.", held.Name)}
	kept := map[string]bool{}
	for _, one := range change.options {
		if one.id == "" {
			continue
		}
		if was, there := p.was[one.id]; !there || was.Name != one.was {
			return changed
		}
		kept[one.id] = true
	}
	for _, one := range current {
		if !kept[one.ID] {
			p.removed = append(p.removed, one)
		}
		if kept[one.ID] == slices.Contains(change.removed, one.ID) {
			return changed
		}
	}
	if len(p.removed) != len(change.removed) {
		return changed
	}
	wrong := refusals{}
	for from, to := range change.replacements {
		was := p.was[from]
		switch {
		case was.ID == "":
			wrong.add("replacements", held.Name, "una sostituzione è per un'opzione che non c'è.")
		case !slices.ContainsFunc(p.removed, func(o optionRow) bool { return o.ID == from }):
			wrong.add("replacements."+from, held.Name, "%q non viene tolta, non si indica chi ne prende il posto.", was.Name)
		case to != "" && !kept[to]:
			wrong.add(from, was.Name, "i suoi record devono passare a un'opzione che resta.")
		}
	}
	return wrong.err()
}

func (p *optionsPlan) turnOnColors(held fieldRow, sent bool) error {
	if !sent {
		return nil
	}
	settings := map[string]json.RawMessage{}
	if err := json.Unmarshal(held.Settings, &settings); err != nil {
		return fmt.Errorf("read the settings of the field: %w", err)
	}
	if string(settings["enable_option_colors"]) != "true" {
		settings["enable_option_colors"] = json.RawMessage("true")
		p.colors = settings
	}
	return nil
}

func (s *Store) optionRows(ctx context.Context, c Caller, fieldID string) ([]optionRow, error) {
	found, err := s.db.Query(ctx, `SELECT id, coalesce(name, ''), coalesce(sort_order, 0), settings FROM custom_field_options
		WHERE tenant_id = $1 AND custom_field_id = $2 ORDER BY sort_order, id`, c.WorkspaceID, fieldID)
	if err != nil {
		return nil, fmt.Errorf("read the options: %w", err)
	}
	var options []optionRow
	var one optionRow
	var settings []byte
	_, err = pgx.ForEachRow(found, []any{&one.ID, &one.Name, &one.Order, &settings}, func() error {
		one.Settings = nil
		s.readSettings(one.ID, settings, &one.Settings)
		options = append(options, one)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the options: %w", err)
	}
	return options, nil
}

// apply writes the plan, with the history in the order Relaticle writes it: the options made and changed,
// the records moved, the options removed, the field.
func (s *Store) apply(ctx context.Context, c Caller, o Origin, e Entity, held fieldRow, p optionsPlan) error {
	moves, err := s.move(ctx, c, o, e, held, p)
	if err != nil {
		return err
	}
	now := s.now()
	lines, added, altered := s.optionLines(c, o, p)
	if err := s.writeOptions(ctx, c, held.ID, p, added, altered, now); err != nil {
		return err
	}
	lines = append(lines, moves...)
	for _, gone := range p.removed {
		lines = append(lines, s.settingLine(c, o, optionSubject, gone.ID, "deleted", map[string]any{"old": map[string]any{
			"name": gone.Name, "settings": optionSettings(gone.Settings, gone.color(), gone.description())}}))
	}
	settings := held.Settings
	if p.colors != nil {
		if settings, err = json.Marshal(p.colors); err != nil {
			return err
		}
		lines = append(lines, s.settingLine(c, o, fieldSubject, held.ID, "updated", map[string]any{
			"attributes": map[string]any{"settings": settings}, "old": map[string]any{"settings": held.Settings}}))
	}
	if _, err := s.db.Exec(ctx, "UPDATE custom_fields SET settings = $2::json, updated_at = $3 WHERE id = $1",
		held.ID, string(settings), now); err != nil {
		return fmt.Errorf("change the field: %w", err)
	}
	return s.addHistory(ctx, lines...)
}

func (s *Store) optionCreated(c Caller, o Origin, one optionRow) save {
	return s.settingLine(c, o, optionSubject, one.ID, "created",
		map[string]any{"attributes": map[string]any{"name": one.Name, "settings": one.Settings}})
}

// optionLines are the lines of the options made and changed, and those options. One that only moved in the
// list is written and not told.
func (s *Store) optionLines(c Caller, o Origin, p optionsPlan) (lines []save, added, altered []optionRow) {
	for _, one := range p.wanted {
		was, there := p.was[one.ID]
		if !there {
			added = append(added, one)
			lines = append(lines, s.optionCreated(c, o, one))
			continue
		}
		before, after := map[string]any{}, map[string]any{}
		if one.Name != was.Name {
			before["name"], after["name"] = was.Name, one.Name
		}
		if one.color() != was.color() || one.description() != was.description() {
			before["settings"] = optionSettings(was.Settings, was.color(), was.description())
			after["settings"] = one.Settings
		}
		if len(after) > 0 {
			lines = append(lines, s.settingLine(c, o, optionSubject, one.ID, "updated", map[string]any{"attributes": after, "old": before}))
		}
		if len(after) > 0 || one.Order != was.Order {
			altered = append(altered, one)
		}
	}
	return lines, added, altered
}

// writeOptions removes first, then renames: a name is one option's at a time, so two that swap theirs go by
// way of their ids.
func (s *Store) writeOptions(ctx context.Context, c Caller, fieldID string, p optionsPlan, added, altered []optionRow, now pgtype.Timestamp) error {
	if len(p.removed) > 0 {
		ids := make([]string, len(p.removed))
		for i, gone := range p.removed {
			ids[i] = gone.ID
		}
		if _, err := s.db.Exec(ctx, "DELETE FROM custom_field_options WHERE tenant_id = $1 AND id = ANY($2)", c.WorkspaceID, ids); err != nil {
			return fmt.Errorf("remove the options: %w", err)
		}
	}
	var ids, names, settings, renamed []string
	var orders []int64
	for _, one := range altered {
		written, err := json.Marshal(one.Settings)
		if err != nil {
			return err
		}
		ids, names, orders = append(ids, one.ID), append(names, one.Name), append(orders, one.Order)
		// An option whose settings stay keeps them as they are written.
		if one.color() == p.was[one.ID].color() && one.description() == p.was[one.ID].description() {
			written = nil
		}
		settings = append(settings, string(written))
		if one.Name != p.was[one.ID].Name {
			renamed = append(renamed, one.ID)
		}
	}
	if len(renamed) > 0 {
		if _, err := s.db.Exec(ctx, "UPDATE custom_field_options SET name = id WHERE tenant_id = $1 AND id = ANY($2)", c.WorkspaceID, renamed); err != nil {
			return fmt.Errorf("rename the options: %w", err)
		}
	}
	if len(ids) > 0 {
		if _, err := s.db.Exec(ctx, `UPDATE custom_field_options o SET name = n.name, sort_order = n.place,
			settings = coalesce(nullif(n.settings, '')::json, o.settings), updated_at = $2
			FROM unnest($3::text[], $4::text[], $5::int8[], $6::text[]) n (id, name, place, settings) WHERE o.tenant_id = $1 AND o.id = n.id`,
			c.WorkspaceID, now, ids, names, orders, settings); err != nil {
			return fmt.Errorf("change the options: %w", err)
		}
	}
	return s.insertOptions(ctx, c, fieldID, added, now)
}

func (s *Store) insertOptions(ctx context.Context, c Caller, fieldID string, added []optionRow, now pgtype.Timestamp) error {
	if len(added) == 0 {
		return nil
	}
	var ids, names, settings []string
	var orders []int64
	for _, one := range added {
		written, err := json.Marshal(one.Settings)
		if err != nil {
			return err
		}
		ids, names, orders, settings = append(ids, one.ID), append(names, one.Name), append(orders, one.Order), append(settings, string(written))
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO custom_field_options (id, tenant_id, custom_field_id, name, sort_order, settings, created_at, updated_at)
		SELECT n.id, $1, $2, n.name, n.place, n.settings::json, $3, $3 FROM unnest($4::text[], $5::text[], $6::int8[], $7::text[]) n (id, name, place, settings)`,
		c.WorkspaceID, fieldID, now, ids, names, orders, settings); err != nil {
		return fmt.Errorf("add the options: %w", err)
	}
	return nil
}

// mover is a record with a removed option in the field.
type mover struct {
	id   string
	live bool
	one  pgtype.Text
	many []byte
}

// movers locks the records that hold a removed option, in the order of their ids, and reads what they hold.
func (s *Store) movers(ctx context.Context, c Caller, e Entity, fieldID string, removed []string) ([]mover, error) {
	found, err := s.db.Query(ctx, "SELECT r.id, r.deleted_at IS NULL, v.string_value, v.json_value FROM custom_field_values v JOIN "+
		e.Table+" r ON r.id = v.entity_id AND r.workspace_id = $1 WHERE v.tenant_id = $1 AND v.entity_type = $2 AND v.custom_field_id = $3"+
		" AND (v.string_value = ANY($4) OR EXISTS (SELECT 1 FROM json_array_elements_text("+asList("v.json_value")+") x (value) WHERE x.value = ANY($4)))"+
		" ORDER BY r.id FOR NO KEY UPDATE OF r", c.WorkspaceID, e.Type, fieldID, removed)
	if err != nil {
		return nil, fmt.Errorf("lock the records that move: %w", err)
	}
	var all []mover
	var one mover
	_, err = pgx.ForEachRow(found, []any{&one.id, &one.live, &one.one, &one.many}, func() error {
		all = append(all, one)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("lock the records that move: %w", err)
	}
	return all, nil
}

// move takes every record of a removed option, a deleted one too, to where the change says, and answers the
// line of each. One that a live record holds needs to be told where.
func (s *Store) move(ctx context.Context, c Caller, o Origin, e Entity, held fieldRow, p optionsPlan) ([]save, error) {
	if len(p.removed) == 0 {
		return nil, nil
	}
	gone, names := []string{}, map[string]string{}
	for _, one := range p.removed {
		gone, names[one.ID] = append(gone, one.ID), one.Name
	}
	for _, one := range p.wanted {
		names[one.ID] = one.Name
	}
	holding, err := s.movers(ctx, c, e, held.ID, gone)
	if err != nil {
		return nil, err
	}
	var (
		lines         []save
		ids           []string
		strs, jsons   []pgtype.Text
		unsaid        = map[string]int{}
		kind          = fieldKinds[held.Type]
		moved, column = field{ID: held.ID, Code: held.Code, Name: held.Name, Type: held.Type}, kind.column
	)
	for _, id := range gone {
		moved.Options = append(moved.Options, option{ID: id, Name: names[id]})
	}
	for _, one := range p.wanted {
		moved.Options = append(moved.Options, option{ID: one.ID, Name: one.Name})
	}
	for _, h := range holding {
		before := value{field: moved}
		if column == jsonColumn {
			before.kept.JsonValue = h.many
		} else {
			before.kept.StringValue = h.one
		}
		had := before.list()
		if column != jsonColumn {
			had = []string{h.one.String}
		}
		keeps := []string{}
		for _, choice := range had {
			if slices.Contains(gone, choice) {
				to, told := p.replacements[choice]
				if !told && h.live {
					unsaid[choice]++
				}
				choice = to
			}
			if choice != "" && !slices.Contains(keeps, choice) {
				keeps = append(keeps, choice)
			}
		}
		after := value{field: moved}
		var one, many pgtype.Text
		if column == jsonColumn {
			written, err := json.Marshal(keeps)
			if err != nil {
				return nil, err
			}
			after.kept.JsonValue, many = written, pgtype.Text{String: string(written), Valid: true}
		} else if len(keeps) > 0 {
			one = pgtype.Text{String: keeps[0], Valid: true}
			after.kept.StringValue = one
		}
		ids, strs, jsons = append(ids, h.id), append(strs, one), append(jsons, many)
		line := save{caller: c, origin: o, entity: e, id: h.id, at: s.now()}
		line.change(held.Code, held.Name, held.Type, before.logged(), after.logged())
		lines = append(lines, line)
	}
	if err := refuseUnsaid(p.removed, unsaid); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	if _, err := s.db.Exec(ctx, `UPDATE custom_field_values v SET string_value = n.one, json_value = n.many::json
		FROM unnest($4::text[], $5::text[], $6::text[]) n (entity, one, many)
		WHERE v.tenant_id = $1 AND v.entity_type = $2 AND v.custom_field_id = $3 AND v.entity_id = n.entity`,
		c.WorkspaceID, e.Type, held.ID, ids, strs, jsons); err != nil {
		return nil, fmt.Errorf("move the records: %w", err)
	}
	return lines, nil
}

// refuseUnsaid refuses the removal of options that live records hold with nowhere said for them to go.
func refuseUnsaid(removed []optionRow, held map[string]int) error {
	var said []string
	for _, one := range removed {
		switch n := held[one.ID]; {
		case n == 1:
			said = append(said, fmt.Sprintf("%q è su un record: indica l'opzione che ne prende il posto.", one.Name))
		case n > 1:
			said = append(said, fmt.Sprintf("%q è su %d record: indica l'opzione che ne prende il posto.", one.Name, n))
		}
	}
	if said == nil {
		return nil
	}
	return &InputError{strings.Join(said, " ")}
}
