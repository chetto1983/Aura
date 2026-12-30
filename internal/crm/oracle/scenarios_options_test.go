//go:build crm_oracle

package oracle

import (
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// optionList is a change to the options of a field as the settings send it, made from the list as it
// is in the recorded rows.
type optionList struct {
	options      []m
	removed      l
	replacements m
}

func (s *scenarios) change(field string) *optionList {
	s.t.Helper()
	rows := collect(s.t, s.db, pgx.RowTo[[]string], "SELECT ARRAY[id, name]::text[] FROM custom_field_options WHERE custom_field_id = $1 ORDER BY sort_order, id", field)
	list := &optionList{options: []m{}, removed: l{}, replacements: m{}}
	for _, row := range rows {
		list.options = append(list.options, m{"id": row[0], "was": row[1], "name": row[1]})
	}
	return list
}

func (o *optionList) body() m {
	options := l{}
	for _, one := range o.options {
		options = append(options, one)
	}
	return m{"options": options, "removed": o.removed, "replacements": o.replacements}
}

func (o *optionList) index(name string) int {
	i := slices.IndexFunc(o.options, func(one m) bool { return one["was"] == name })
	if i < 0 {
		panic("no option is called " + name)
	}
	return i
}

func (o *optionList) id(name string) string { return o.options[o.index(name)]["id"].(string) }

func (o *optionList) set(name, member string, value any) *optionList {
	o.options[o.index(name)][member] = value
	return o
}

func (o *optionList) add(name string, more ...any) *optionList {
	one := m{"name": name}
	for i := 0; i+1 < len(more); i += 2 {
		one[more[i].(string)] = more[i+1]
	}
	o.options = append(o.options, one)
	return o
}

// made is an option an earlier step made, as that step left it.
func (o *optionList) made(id, name string) *optionList {
	o.options = append(o.options, m{"id": id, "was": name, "name": name})
	return o
}

func (o *optionList) remove(names ...string) *optionList {
	for _, name := range names {
		i := o.index(name)
		o.removed = append(o.removed, o.options[i]["id"])
		o.options = slices.Delete(o.options, i, i+1)
	}
	return o
}

func (o *optionList) move(from, to string) *optionList {
	o.replacements[from] = to
	return o
}

func (s *scenarios) put(want outcome, field string, list *optionList) {
	s.putRaw(want, field, list.body())
}

func (s *scenarios) putRaw(want outcome, field string, body m) {
	s.add(want, anna, nil, http.MethodPut+settingsAPI+"fields/company/"+field+"/options", body)
}

func (s *scenarios) options(field string) {
	s.ok(anna, nil, http.MethodGet+settingsAPI+"fields/company/"+field+"/options", m{})
}

func (s *scenarios) settingsOptions() {
	zona, interessi := s.fieldID("company", "zona"), s.fieldID("company", "interessi")
	agora := s.id("companies", "Società Àgorà & Figli")

	s.begin("settings-options-edit")
	s.put(some, zona, s.change(zona).add("Isole"))
	list := s.change(zona).made("<id 1>", "Isole").set("Nord", "name", "Settentrione")
	slices.Reverse(list.options)
	s.put(some, zona, list)
	s.options(zona)
	s.ok(bruno, agent, "get-company-tool", m{"id": agora})
	s.refuse(bruno, agent, "create-company-tool", m{"name": "Prova", "custom_fields": m{"zona": "Nord"}})
	s.ok(bruno, agent, "create-company-tool", m{"name": "Prova", "custom_fields": m{"zona": "Settentrione"}})

	s.begin("settings-options-colours-and-descriptions")
	s.put(some, zona, s.change(zona).set("Nord", "color", "#266df0").set("Sud", "description", "  Sotto Roma  "))
	// Nothing sent is different from what is there.
	s.put(refused, zona, s.change(zona))
	s.put(some, zona, s.change(zona).set("Sud", "description", ""))
	s.put(refused, zona, s.change(zona).set("Nord", "color", "").set("Centro", "description", nil))
	s.put(some, zona, s.change(zona).set("Centro", "description", strings.Repeat("d", 500)))
	for _, colour := range []any{"red", "#123456", "#266DF0", 7} {
		s.put(refused, zona, s.change(zona).set("Nord", "color", colour))
	}
	s.put(refused, zona, s.change(zona).set("Nord", "description", strings.Repeat("d", 501)))
	s.put(refused, zona, s.change(zona).set("Nord", "description", 7))
	s.put(some, zona, s.change(zona).add("Estero", "color", "#05d17e", "description", "Fuori Italia"))
	s.options(zona)

	s.begin("settings-options-names")
	s.put(some, zona, s.change(zona).set("Nord", "name", "Sud").set("Sud", "name", "Nord"))
	s.options(zona)
	s.begin("settings-options-names-case")
	s.put(some, zona, s.change(zona).set("Nord", "name", "NORD"))
	s.begin("settings-options-names-blanks")
	s.put(some, zona, s.change(zona).set("Centro", "name", "  Centrale  "))
	s.begin("settings-options-names-refused")
	for _, name := range []any{"Sud", "sud", "", "   ", strings.Repeat("y", 256), 7, nil} {
		s.put(refused, zona, s.change(zona).set("Nord", "name", name))
	}
	s.put(refused, zona, s.change(zona).add("sud"))
	s.put(refused, zona, s.change(zona).add("Nuova").add("nuova"))
	s.put(some, zona, s.change(zona).set("Nord", "name", strings.Repeat("y", 255)))
	s.begin("settings-options-name-of-a-removed-one")
	s.put(some, zona, s.change(zona).add("Provvisoria"))
	s.put(some, zona, s.change(zona).made("<id 1>", "Provvisoria").remove("Provvisoria").add("Provvisoria"))

	s.begin("settings-options-old-list")
	s.put(some, zona, s.change(zona).set("Nord", "name", "Settentrione").add("Isole"))
	s.put(refused, zona, s.change(zona).set("Nord", "name", "Alta Italia"))
	s.put(refused, zona, s.change(zona))
	s.put(refused, zona, s.change(zona).add("Estero"))
	s.options(zona)

	s.begin("settings-options-malformed")
	s.putRaw(refused, zona, m{})
	s.putRaw(refused, zona, m{"options": l{}, "removed": l{}})
	s.putRaw(refused, zona, m{"options": "Nord", "removed": l{}})
	s.putRaw(refused, zona, m{"options": l{"Nord"}, "removed": l{}})
	s.putRaw(refused, zona, m{"options": s.change(zona).body()["options"]})
	s.put(refused, zona, s.change(zona).set("Nord", "id", nobody))
	s.put(refused, zona, s.change(zona).set("Nord", "was", nil))
	s.put(refused, zona, s.change(zona).set("Nord", "records", 3))
	twice := s.change(zona)
	twice.options = append(twice.options, twice.options[0])
	s.put(refused, zona, twice)
	left := s.change(zona)
	left.options = left.options[1:]
	s.put(refused, zona, left)
	both := s.change(zona)
	both.removed = l{both.id("Nord")}
	s.put(refused, zona, both)
	// A new option may say what it was, which says nothing.
	s.put(some, zona, s.change(zona).add("Nuova", "was", "Nuova"))

	s.begin("settings-options-removed-unknown")
	unknown := s.change(zona).add("Nuova")
	unknown.removed = l{nobody}
	s.put(refused, zona, unknown)

	s.begin("settings-options-replacement-of-a-kept-one")
	stray := s.change(zona).add("Nuova")
	stray.replacements = m{stray.id("Nord"): stray.id("Sud")}
	s.put(refused, zona, stray)

	s.begin("settings-options-remove-unused")
	s.put(some, zona, s.change(zona).add("Provvisoria").add("Altra"))
	s.options(zona)
	gone := s.change(zona).made("<id 1>", "Provvisoria")
	gone.removed = l{"<id 2>"}
	s.put(some, zona, gone)

	nord, sud := s.change(zona).id("Nord"), s.change(zona).id("Sud")
	s.begin("settings-options-remove-used")
	s.put(refused, zona, s.change(zona).remove("Nord"))
	s.put(refused, zona, s.change(zona).remove("Nord").move(nord, nord))
	s.put(refused, zona, s.change(zona).remove("Nord").move(nord, nobody))
	s.put(refused, zona, s.change(zona).remove("Nord", "Sud").move(nord, sud).move(sud, nord))
	s.put(some, zona, s.change(zona).remove("Nord").move(nord, sud))
	s.options(zona)

	// An empty destination empties the field of the records.
	s.begin("settings-options-remove-and-empty")
	s.put(some, zona, s.change(zona).remove("Nord").move(nord, ""))

	s.begin("settings-options-remove-and-move-to-a-new-one")
	s.put(refused, zona, s.change(zona).remove("Nord").add("Nuova").move(nord, "Nuova"))

	cavi, quadri := s.change(interessi).id("Cavi"), s.change(interessi).id("Quadri")
	s.begin("settings-options-remove-from-lists")
	s.ok(anna, nil, "update-company-tool", m{"id": agora, "custom_fields": m{"interessi": l{"Quadri", "Cavi", "Luci"}}})
	s.put(refused, interessi, s.change(interessi).remove("Quadri"))
	s.put(some, interessi, s.change(interessi).remove("Quadri").move(quadri, cavi))
	s.options(interessi)
	s.ok(bruno, agent, "get-company-tool", m{"id": agora})

	s.begin("settings-options-remove-held-by-a-deleted-record")
	s.put(some, zona, s.change(zona).add("Provvisoria"))
	s.ok(anna, nil, "create-company-tool", m{"name": "Prova Sparita Srl", "custom_fields": m{"zona": "Provvisoria"}})
	s.ok(anna, nil, "delete-company-tool", m{"id": "<id 2>"})
	held := s.change(zona)
	held.removed = l{"<id 1>"}
	s.put(some, zona, held)

	text, tags := s.fieldID("company", "indirizzo"), s.fieldID("company", "etichette")
	s.begin("settings-options-of-a-field-without")
	s.options(text)
	s.putRaw(refused, text, m{"options": l{m{"name": "Uno"}}, "removed": l{}})
	s.options(tags)
	s.put(refused, tags, s.change(tags).add("nuova"))
	s.putRaw(refused, nobody, m{"options": l{m{"name": "Uno"}}, "removed": l{}})
	s.add(refused, anna, nil, http.MethodPut+settingsAPI+"fields/people/"+zona+"/options", s.change(zona).body())
	s.options(zona)

	s.begin("settings-options-limit")
	s.put(refused, zona, addNumbered(s.change(zona), 48))
	s.put(some, zona, addNumbered(s.change(zona), 47))
}

func addNumbered(list *optionList, n int) *optionList {
	for _, name := range numbered(n) {
		list.add(name.(string))
	}
	return list
}

func (s *scenarios) settingsStages() {
	stage := s.fieldID("opportunity", "stage")
	put := func(want outcome, list *optionList) {
		s.add(want, anna, nil, http.MethodPut+settingsAPI+"stages", list.body())
	}
	read := func() { s.ok(anna, nil, http.MethodGet+settingsAPI+"stages", m{}) }
	id := func(name string) string { return s.change(stage).id(name) }
	deal := s.id("opportunities", "Trattativa 01")

	s.begin("settings-stages-add-drag-remove")
	put(some, s.change(stage).add("Sopralluogo", "color", "#02b9eb"))
	s.ok(bruno, nil, "update-opportunity-tool", m{"id": deal, "custom_fields": m{"stage": "Sopralluogo"}})
	read()
	put(refused, s.change(stage).made("<id 1>", "Sopralluogo").remove("Sopralluogo"))
	put(some, s.change(stage).made("<id 1>", "Sopralluogo").remove("Sopralluogo").move("<id 1>", id("Prospezione")))
	s.ok(anna, agent, "get-opportunity-tool", m{"id": deal})
	read()

	s.begin("settings-stages-won")
	put(some, s.change(stage).set("Chiusa vinta", "name", "Vinta"))
	s.ok(anna, agent, "get-crm-summary-tool", m{})
	// The same change sent again is made from a list that has changed.
	put(refused, s.change(stage).set("Chiusa vinta", "name", "Vinta"))

	s.begin("settings-stages-remove-won")
	put(refused, s.change(stage).remove("Chiusa vinta"))
	put(some, s.change(stage).remove("Chiusa vinta").move(id("Chiusa vinta"), id("Chiusa persa")))
	read()
	s.ok(anna, agent, "get-crm-summary-tool", m{})

	held := s.scalar("SELECT string_value FROM custom_field_values WHERE custom_field_id = $1 AND entity_id = $2", stage, deal)
	name := s.scalar("SELECT name FROM custom_field_options WHERE id = $1", held)
	other := "Prospezione"
	if name == other {
		other = "Qualificazione"
	}
	s.begin("settings-stages-remove-with-a-deleted-deal")
	s.ok(anna, nil, "delete-opportunity-tool", m{"id": deal})
	put(some, s.change(stage).remove(name).move(held, id(other)))

	s.begin("settings-stages-edit")
	list := s.change(stage).set("Prospezione", "description", "Primo contatto").set("Qualificazione", "name", "Qualifica")
	list.options[0], list.options[1] = list.options[1], list.options[0]
	put(some, list)
	put(refused, s.change(stage).set("Qualificazione", "name", "Altro"))
	put(refused, s.change(stage))
	read()

	s.begin("settings-stages-none-left")
	put(refused, &optionList{options: []m{}, removed: l{}, replacements: m{}})
}
