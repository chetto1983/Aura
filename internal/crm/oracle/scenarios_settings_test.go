//go:build crm_oracle

package oracle

import (
	"net/http"
	"strings"
)

const settingsAPI = " /api/v1/aura/"

func (s *scenarios) settings() {
	s.settingsCreates()
	s.settingsNames()
	s.settingsLimit()
	s.settingsChanges()
	s.settingsDeletes()
	s.settingsMember()
	s.settingsOptions()
	s.settingsStages()
}

func (s *scenarios) fieldID(entity, code string) string {
	s.t.Helper()
	return s.scalar("SELECT id FROM custom_fields WHERE entity_type = $1 AND code = $2", entity, code)
}

// post asks for a new field, patch and drop for a change to one, whose id an earlier step may have made.
func (s *scenarios) post(want outcome, by person, entity string, body m) {
	s.add(want, by, nil, http.MethodPost+settingsAPI+"fields/"+entity, body)
}

func (s *scenarios) patch(want outcome, by person, entity, id string, body m) {
	s.add(want, by, nil, http.MethodPatch+settingsAPI+"fields/"+entity+"/"+id, body)
}

func (s *scenarios) drop(want outcome, by person, entity, id string) {
	s.add(want, by, nil, http.MethodDelete+settingsAPI+"fields/"+entity+"/"+id, m{})
}

func (s *scenarios) listFields(entity string) {
	s.ok(anna, nil, http.MethodGet+settingsAPI+"fields/"+entity, m{})
}

func (s *scenarios) settingsCreates() {
	s.begin("settings-field-choice")
	s.post(some, anna, "company", m{"name": "Regione", "type": "select", "options": l{"Nord-Ovest", "Nord-Est", "Sud"}})
	s.ok(bruno, nil, "create-company-tool", m{"name": "Prova Regione Srl", "custom_fields": m{"regione": "Sud"}})
	s.ok(bruno, agent, "list-companies-tool", m{"filter": m{"custom_fields": m{"regione": m{"$eq": "Sud"}}}})
	s.ok(bruno, agent, "get-crm-schema-tool", m{"entity_type": "company"})
	s.listFields("company")

	s.begin("settings-field-of-each-type")
	s.post(some, anna, "company", m{"name": "Nota breve", "type": "text"})
	s.post(some, anna, "company", m{"name": "Sedi", "type": "number"})
	s.post(some, anna, "company", m{"name": "Rinnovo", "type": "date"})
	s.post(some, dario, "company", m{"name": "Canali", "type": "multi-select", "options": l{"Fiera", "Web"}})
	s.post(some, anna, "people", m{"name": "Lingua", "type": "select", "options": l{"Italiano", "Inglese"}})
	s.post(some, anna, "opportunity", m{"name": "Lotto", "type": "text"})
	s.ok(bruno, nil, "create-company-tool", m{"name": "Prova Campi Srl", "custom_fields": m{"nota_breve": "a", "sedi": 3, "rinnovo": "2027-01-31", "canali": l{"Web"}}})
	s.ok(carla, nil, "create-people-tool", m{"name": "Prova Lingua", "custom_fields": m{"lingua": "Inglese"}})
	s.listFields("company")

	s.begin("settings-field-types-beyond-the-form")
	for _, kind := range []string{"textarea", "rich-editor", "currency", "date-time", "toggle", "checkbox", "color-picker", "email", "phone", "link", "tags-input"} {
		s.post(some, anna, "company", m{"name": "Campo " + kind, "type": kind})
	}
	for _, kind := range []string{"radio", "checkbox-list", "toggle-buttons"} {
		s.post(some, anna, "company", m{"name": "Campo " + kind, "type": kind, "options": l{"Uno", "Due"}})
	}
	s.ok(bruno, nil, "create-company-tool", m{"name": "Prova Tipi Srl", "custom_fields": m{"campo_currency": 10, "campo_toggle": true, "campo_radio": "Due"}})

	s.begin("settings-field-types-refused")
	for _, kind := range []any{"domain", "record", "file-upload", "nonsense", "", "SELECT", nil, 7} {
		s.post(refused, anna, "company", m{"name": "Campo strano", "type": kind})
	}
	s.post(refused, anna, "company", m{"name": "Senza tipo"})
	s.post(refused, anna, "company", m{})

	s.begin("settings-field-choices")
	s.post(refused, anna, "company", m{"name": "Senza scelte", "type": "select"})
	for _, options := range []any{l{}, "Uno", l{"Uno", "uno"}, l{"Uno", ""}, l{"Uno", "   "}, l{strings.Repeat("x", 256)}, numbered(51)} {
		s.post(refused, anna, "company", m{"name": "Scelte sbagliate", "type": "select", "options": options})
	}
	s.post(refused, anna, "company", m{"name": "Testo con scelte", "type": "text", "options": l{"Uno"}})
	s.post(some, anna, "company", m{"name": "Lunga giusta", "type": "select", "options": l{strings.Repeat("x", 255), "  Con spazi  "}})
	// A number among the choices is the text of it.
	s.post(some, anna, "company", m{"name": "Con un numero", "type": "select", "options": l{"Uno", 2}})
	s.post(some, anna, "company", m{"name": "Tante", "type": "multi-select", "options": numbered(50)})
}

func numbered(n int) l {
	list := make(l, n)
	for i := range list {
		list[i] = "Scelta " + strings.Repeat("i", i+1)
	}
	return list
}

func (s *scenarios) settingsNames() {
	s.begin("settings-field-name-taken")
	for _, name := range []string{"Zona", "zONA", "  Zona  ", "Vecchio codice", "Dipendenti", "ICP"} {
		s.post(refused, anna, "company", m{"name": name, "type": "text"})
	}
	// Another kind of record may have the same name, and a record's own name is no field.
	s.post(some, anna, "people", m{"name": "Zona", "type": "text"})
	s.post(some, anna, "company", m{"name": "Nome", "type": "text"})

	s.begin("settings-field-name-length")
	for _, name := range []any{"", "   ", nil, 12, true} {
		s.post(refused, anna, "company", m{"name": name, "type": "text"})
	}
	s.post(some, anna, "company", m{"name": strings.Repeat("a", 50), "type": "text"})
	for _, length := range []int{51, 255, 256} {
		s.post(refused, anna, "company", m{"name": strings.Repeat("b", length), "type": "text"})
	}
	s.post(some, anna, "company", m{"name": strings.Repeat("à", 50), "type": "text"})

	s.begin("settings-field-codes")
	for _, name := range []string{"[aura-misura] Regione", "Città d'Àgorà", "Codice A", "Codice-A", "Codice_A?", "€€€", "???", "123", "  Spazi   in mezzo  ", "name", "Created At"} {
		s.post(some, anna, "company", m{"name": name, "type": "text"})
	}
	s.listFields("company")

	// The letters and signs that taking the accents away does not turn into Latin ones.
	s.begin("settings-field-codes-letters")
	for _, name := range []string{"Mail@Casa", "Chiocciola @ ufficio", "@", "Straße", "Læring Æ", "Œuvre", "Søk Ø", "Đorđe", "Łódź"} {
		s.post(some, anna, "company", m{"name": name, "type": "text"})
	}

	s.begin("settings-field-extra-arguments")
	s.post(some, anna, "company", m{"name": "Con codice", "type": "text", "code": "scelto_da_me", "settings": m{"encrypted": true}, "entity_type": "people"})
	s.post(refused, anna, "task", m{"name": "Di un compito", "type": "text"})
	s.post(refused, anna, "note", m{"name": "Di una nota", "type": "text"})
}

// settingsLimit fills an entity with fields that no call made, to read where Relaticle stops.
func (s *scenarios) settingsLimit() {
	fill := func(count, active string) string {
		return `INSERT INTO custom_fields (id, tenant_id, code, name, type, entity_type, sort_order, validation_rules, active, system_defined, settings, created_at, updated_at)
			SELECT '01zzzzzzzzzzzzzzzzzzzz' || lpad(g::text, 4, '0'), tenant_id, 'pieno_' || g, 'Pieno ' || g, type, entity_type, 100 + g, validation_rules, ` + active + `, false, settings, created_at, updated_at
			FROM custom_fields, generate_series(1, ` + count + `) g WHERE entity_type = 'people' AND code = 'job_title'`
	}
	s.begin("settings-field-limit", fill("500", "true"))
	s.post(refused, anna, "people", m{"name": "Uno di troppo", "type": "text"})
	s.post(some, anna, "company", m{"name": "Altra entità", "type": "text"})

	// People have six fields, one of them Relaticle's own: with 43 more there is room for one.
	s.begin("settings-field-limit-last", fill("43", "true"))
	s.post(some, anna, "people", m{"name": "L'ultimo", "type": "text"})
	s.post(refused, anna, "people", m{"name": "Uno di troppo", "type": "text"})

	s.begin("settings-field-limit-hidden", fill("500", "false"))
	s.post(refused, anna, "people", m{"name": "Uno di troppo", "type": "text"})
}

func (s *scenarios) settingsChanges() {
	zona, note := s.fieldID("company", "zona"), s.fieldID("company", "indirizzo")

	s.begin("settings-field-rename")
	s.patch(some, anna, "company", zona, m{"name": "Area commerciale"})
	s.patch(some, anna, "company", zona, m{"name": "Area commerciale"})
	s.patch(some, anna, "company", zona, m{"name": "AREA COMMERCIALE"})
	for _, name := range []any{"Pagamento", "vecchio CODICE", "", "   ", nil, 12, strings.Repeat("c", 51), strings.Repeat("c", 256)} {
		s.patch(refused, anna, "company", zona, m{"name": name})
	}
	s.patch(some, anna, "company", zona, m{"name": "  Zona  "})
	s.listFields("company")

	s.begin("settings-field-hide-and-show")
	s.patch(some, anna, "company", zona, m{"active": false})
	s.patch(some, anna, "company", zona, m{"active": false})
	s.refuse(anna, agent, "create-company-tool", m{"name": "Prova", "custom_fields": m{"zona": "Nord"}})
	s.ok(anna, agent, "get-company-tool", m{"id": s.id("companies", "Società Àgorà & Figli")})
	s.patch(some, anna, "company", zona, m{"name": "Zona nascosta"})
	s.patch(some, dario, "company", zona, m{"active": true})
	s.patch(some, anna, "company", zona, m{"active": true})
	s.patch(some, anna, "company", zona, m{"active": false, "name": "Zona insieme"})

	s.begin("settings-field-change-refused")
	for _, body := range []m{{}, {"system": false}, {"code": "altro"}, {"type": "text"}, {"active": "no"}, {"active": nil}} {
		s.patch(refused, anna, "company", note, body)
	}
	s.patch(refused, anna, "people", note, m{"name": "Di altri"})
	s.patch(refused, anna, "company", nobody, m{"name": "Di nessuno"})
	s.patch(refused, anna, "company", nobody, m{})

	costo, amount := s.fieldID("opportunity", "costo"), s.fieldID("opportunity", "amount")
	s.begin("settings-currency")
	s.patch(some, anna, "opportunity", costo, m{"currency": "EUR"})
	s.patch(some, anna, "opportunity", costo, m{"currency": "SUR"})
	s.listFields("opportunity")
	for _, code := range []any{"XXZ", "eur", "", 12, "EURO"} {
		s.patch(refused, anna, "opportunity", costo, m{"currency": code})
	}
	s.patch(refused, anna, "opportunity", costo, m{"currency": nil})
	s.patch(some, anna, "opportunity", costo, m{"currency": "CHF", "name": "Costo in franchi"})
	s.patch(some, anna, "opportunity", amount, m{"currency": "USD"})
	s.patch(refused, anna, "company", note, m{"currency": "EUR"})
	s.listFields("opportunity")

	stage, domains := s.fieldID("opportunity", "stage"), s.fieldID("company", "domains")
	s.begin("settings-system-field")
	s.patch(refused, anna, "opportunity", stage, m{"name": "Passo"})
	s.patch(refused, anna, "opportunity", stage, m{"name": "Fase"})
	s.patch(refused, anna, "opportunity", stage, m{"active": false})
	s.patch(some, anna, "opportunity", stage, m{"active": true})
	s.patch(refused, anna, "company", domains, m{"name": "Siti"})
	s.patch(refused, anna, "company", domains, m{"active": false})
	s.drop(refused, anna, "opportunity", stage)
	s.drop(refused, anna, "opportunity", amount)
	s.drop(refused, anna, "company", domains)
}

func (s *scenarios) settingsDeletes() {
	zona := s.fieldID("company", "zona")

	s.begin("settings-delete-a-field-in-use")
	s.drop(refused, anna, "company", zona)
	s.patch(some, anna, "company", zona, m{"active": false})
	s.drop(some, anna, "company", zona)
	s.drop(refused, anna, "company", zona)
	s.patch(refused, anna, "company", zona, m{"active": true})
	s.listFields("company")
	s.post(some, anna, "company", m{"name": "Zona", "type": "text"})

	s.begin("settings-delete-a-hidden-field")
	s.drop(some, dario, "company", s.fieldID("company", "vecchio_codice"))
	s.drop(refused, anna, "company", nobody)

	s.begin("settings-delete-an-empty-field")
	s.post(some, anna, "company", m{"name": "Mai usato", "type": "select", "options": l{"Uno", "Due"}})
	s.drop(some, anna, "company", "<id 1>")

	s.begin("settings-delete-a-field-left-empty")
	s.post(some, anna, "company", m{"name": "Vuotato", "type": "text"})
	s.ok(bruno, nil, "create-company-tool", m{"name": "Prova Vuota Srl", "custom_fields": m{"vuotato": nil}})
	s.drop(some, anna, "company", "<id 1>")

	s.begin("settings-delete-a-field-of-a-deleted-record")
	s.post(some, anna, "company", m{"name": "Solo cancellati", "type": "text"})
	s.ok(anna, nil, "create-company-tool", m{"name": "Prova Cancellata Srl", "custom_fields": m{"solo_cancellati": "x"}})
	s.ok(anna, nil, "delete-company-tool", m{"id": "<id 2>"})
	// Only a deleted record holds a value, which counts as one.
	s.drop(refused, anna, "company", "<id 1>")
	s.patch(some, anna, "company", "<id 1>", m{"active": false})
	s.drop(some, anna, "company", "<id 1>")

	etichette, title := s.fieldID("company", "etichette"), s.fieldID("people", "job_title")
	s.begin("settings-delete-tags-and-seeded")
	s.drop(refused, anna, "company", etichette)
	s.patch(some, anna, "company", etichette, m{"active": false})
	s.drop(some, anna, "company", etichette)
	s.patch(some, anna, "people", title, m{"name": "Ruolo"})
	s.patch(some, anna, "people", title, m{"active": false})
	s.drop(some, anna, "people", title)
}

func (s *scenarios) settingsMember() {
	zona, hidden := s.fieldID("company", "zona"), s.fieldID("company", "vecchio_codice")
	stage := s.fieldID("opportunity", "stage")
	options := http.MethodPut + settingsAPI + "fields/company/" + zona + "/options"

	s.begin("settings-member-changes-nothing")
	s.post(refused, bruno, "company", m{"name": "Del membro", "type": "text"})
	s.post(refused, carla, "company", m{"name": "Zona", "type": "nonsense"})
	s.patch(refused, bruno, "company", zona, m{"name": "Del membro"})
	s.patch(refused, bruno, "company", zona, m{"active": false})
	s.patch(refused, bruno, "company", nobody, m{"name": "Del membro"})
	s.drop(refused, bruno, "company", hidden)
	s.drop(refused, bruno, "company", nobody)
	s.add(refused, bruno, nil, options, s.change(zona).add("Del membro").body())
	s.add(refused, elena, nil, http.MethodPut+settingsAPI+"stages", s.change(stage).add("Del membro").body())
	s.add(refused, bruno, nil, http.MethodPut+settingsAPI+"stages", m{})
	s.ok(bruno, nil, http.MethodGet+settingsAPI+"stages", m{})
	s.ok(bruno, nil, http.MethodGet+settingsAPI+"fields/company", m{})
}
