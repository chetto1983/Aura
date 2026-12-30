//go:build crm_oracle

package oracle

import (
	"net/http"
	"strings"
)

// nobody is an id in Relaticle's form that no record has.
const nobody = "01zzzzzzzzzzzzzzzzzzzzzzzz"

// creates start from the recorded rows and only create, so that a service that can do no other write
// yet can replay them.
func (s *scenarios) creates() {
	s.createWhole()
	s.createNames()
	s.createValues()
	s.createLinked()
	s.createByNoCallOfAuras()
}

func (s *scenarios) createWhole() {
	zone, nord := s.option("company", "zona", "Sud"), s.id("companies", "Acme Nord")
	whole := func(name, domain string) m {
		return m{"name": name, "account_owner_id": s.user(bruno), "custom_fields": m{
			"icp": true, "domains": l{domain}, "linkedin": l{"https://linkedin.example/company/prova"},
			"settore": "Impianti", "indirizzo": "Via Prova 2\n00100 Roma", "profilo": "<p>Azienda <strong>di prova</strong></p>",
			"dipendenti": 12, "fatturato": 1500.5, "cliente_dal": "2025-03-04", "ultima_visita": "2026-11-05T09:30:00+01:00",
			"fornitore": true, "contratto_firmato": false, "colore": "#12ab9F", "email_amministrazione": l{"conti@" + domain},
			"centralino": l{"+39 02 7654321"}, "sito": l{"https://" + domain}, "etichette": l{"vip", "fiera"}, "zona": zone, "pagamento": "Carta",
			"dimensione": "Grande", "interessi": l{"Cavi", "Luci"}, "certificazioni": l{"ISO 14001"},
		}}
	}
	s.begin("create-company-every-field")
	s.ok(anna, nil, "create-company-tool", whole("Prova Intera Srl", "intera.example"))
	s.ok(bruno, agent, "create-company-tool", whole("Prova Intera Due Srl", "intera-due.example"))

	s.begin("create-people-every-field")
	s.ok(carla, nil, "create-people-tool", m{"name": "Mario Prova", "company_id": nord, "custom_fields": m{
		"emails": l{"mario@prova.example", "m.prova@posta.example"}, "phone_number": l{"+442079460111"}, "job_title": "Tecnico",
		"linkedin": l{"https://linkedin.example/in/mario"}, "compleanno": "1984-06-07",
	}})

	s.begin("create-opportunity-every-field")
	s.ok(dario, agent, "create-opportunity-tool", m{
		"name": "Quadro di prova", "company_id": nord, "contact_id": s.id("people", "Bruna Prova"),
		"custom_fields": m{"stage": "Negoziazione/Revisione", "amount": 1234.56, "close_date": "2027-01-31", "probabilita": 40, "costo": 99.9},
	})

	s.begin("create-task-every-field")
	s.ok(elena, agent, "create-task-tool", m{
		"title": "Richiamare per la prova", "assignee_ids": l{s.user(elena), s.user(anna)}, "company_ids": l{nord, s.id("companies", "Rossi Srl")},
		"people_ids": l{s.id("people", "Bruna Prova")}, "opportunity_ids": l{s.id("opportunities", "Trattativa 01")},
		"custom_fields": m{"status": "Da fare", "priority": s.option("task", "priority", "Alta"), "due_date": "2027-01-15T10:30:00Z", "description": "- [ ] prezzo\n- [x] sconto"},
	})

	s.begin("create-note-every-field")
	s.ok(bruno, nil, "create-note-tool", m{
		"title": "Nota di prova", "company_ids": l{nord}, "people_ids": l{s.id("people", "Bruna Prova"), s.id("people", "Ada Esempio")},
		"opportunity_ids": l{s.id("opportunities", "Trattativa 01")}, "custom_fields": m{"body": "<p>Parlato di <strong>quadri</strong></p>"},
	})

	s.begin("create-with-the-name-alone")
	s.ok(anna, nil, "create-company-tool", m{"name": "Solo Nome Srl"})
	s.ok(bruno, agent, "create-people-tool", m{"name": "Solo Nome"})
	s.ok(carla, worker, "create-opportunity-tool", m{"name": "Solo nome"})
	s.ok(dario, nil, "create-task-tool", m{"title": "Solo titolo"})
	s.ok(elena, agent, "create-note-tool", m{"title": "Solo titolo"})

	s.begin("create-two-of-one-name")
	s.ok(anna, agent, "create-company-tool", m{"name": "Rossi Srl"})
	s.ok(bruno, nil, "create-people-tool", m{"name": "Ada Esempio"})

	s.begin("create-with-custom-fields-of-another-shape")
	s.ok(anna, agent, "create-people-tool", m{"name": "Campi vuoti", "custom_fields": m{}})
	s.ok(anna, agent, "create-people-tool", m{"name": "Campi vuoti", "custom_fields": l{}})
	for _, fields := range []any{nil, "job_title", l{"job_title"}} {
		s.refuse(anna, agent, "create-people-tool", m{"name": "Campi", "custom_fields": fields})
	}

	s.begin("create-with-fields-that-are-not-there")
	for _, fields := range []m{{"fax": "02"}, {"dipendenti": 3, "vecchio_codice": "C-0100"}, {"Settore": "x"}, {"fax": nil}} {
		s.refuse(anna, agent, "create-company-tool", m{"name": "Prova Srl", "custom_fields": fields})
	}
	s.ok(bruno, agent, "create-company-tool", m{"name": "Prova Srl", "partita_iva": "0123", "company_id": nord})
	s.ok(bruno, agent, "create-company-tool", m{"name": "Prova Srl", "creation_source": "web", "creator_id": s.user(anna), "id": nobody})

	s.begin("create-with-several-wrong-fields")
	s.refuse(carla, nil, "create-company-tool", m{"name": "", "custom_fields": m{"zona": "Ovest", "dipendenti": "tanti", "domains": l{"non un dominio"}}})
	s.refuse(carla, nil, "create-company-tool", m{"name": "", "custom_fields": m{"dipendenti": "tanti", "domains": l{"non un dominio"}}})
}

func (s *scenarios) createNames() {
	s.begin("create-name-kept")
	for _, name := range []string{
		strings.Repeat("à", 255), strings.Repeat("🚀", 255), "  Blanks Srl  ", "Due  Spazi\u00a0Srl", "Riga uno\nRiga due", "<script>alert(1)</script> & \"Figli\"", "0", "Prova &amp; Figli",
		// A hard blank alone is a name.
		"\u00a0",
	} {
		s.ok(anna, nil, "create-company-tool", m{"name": name})
	}
	s.begin("create-name-refused")
	for _, name := range []any{strings.Repeat("à", 256), "", "   ", nil, 12, true, l{"Prova"}, m{"it": "Prova"}} {
		s.refuse(bruno, agent, "create-company-tool", m{"name": name})
	}
	s.refuse(bruno, agent, "create-company-tool", m{})
	for _, entity := range []string{"people", "opportunity"} {
		s.refuse(carla, agent, "create-"+entity+"-tool", m{"custom_fields": m{}})
		s.refuse(carla, agent, "create-"+entity+"-tool", m{"name": strings.Repeat("x", 256)})
	}
	for _, entity := range []string{"task", "note"} {
		s.refuse(carla, agent, "create-"+entity+"-tool", m{"name": "Il campo è title"})
		s.refuse(carla, agent, "create-"+entity+"-tool", m{"title": strings.Repeat("x", 256)})
		s.refuse(carla, agent, "create-"+entity+"-tool", m{"title": "  "})
	}
	s.begin("create-title-kept")
	s.ok(carla, agent, "create-task-tool", m{"title": strings.Repeat("x", 255)})
	s.ok(carla, agent, "create-note-tool", m{"title": "  Con blanks  "})

	s.begin("create-name-with-blanks-then-found")
	s.ok(anna, nil, "create-company-tool", m{"name": "  Bordo Srl "})
	s.add(none, anna, nil, companies, where(m{"name": m{"$eq": "Bordo Srl"}}))
	s.add(none, anna, nil, companies, where(m{"name": m{"$eq": "  Bordo Srl "}}))
	s.ok(anna, nil, companies, where(m{"name": m{"$contains": "bordo srl"}}))
}

func (s *scenarios) createLinked() {
	gone, bruna := s.id("companies", "Cancellata Srl"), s.id("people", "Bruna Prova")
	nord, deal := s.id("companies", "Acme Nord"), s.id("opportunities", "Trattativa 01")
	// Aura's own account, which made the workspace and with which nobody signs in.
	owner := s.scalar("SELECT id FROM users WHERE email = 'owner@aura-crm.invalid'")
	link := func(want outcome, entity, field string, values ...any) {
		for _, value := range values {
			s.add(want, bruno, agent, "create-"+entity+"-tool", m{nameOf(entity): "Legato", field: value})
		}
	}
	s.begin("create-company-owner")
	link(some, "company", "account_owner_id", s.user(elena), nil, owner)
	link(refused, "company", "account_owner_id", "", nobody, nord, strings.ToUpper(s.user(elena)), 12, l{s.user(elena)})
	s.begin("create-person-company")
	link(some, "people", "company_id", nord, nil)
	link(refused, "people", "company_id", "", gone, bruna, nobody, "Acme Nord", strings.ToUpper(nord), " "+nord+" ", l{nord})
	s.begin("create-deal-company-and-contact")
	link(some, "opportunity", "contact_id", bruna)
	link(refused, "opportunity", "company_id", gone, nobody, bruna)
	link(refused, "opportunity", "contact_id", s.id("people", "Persona Cancellata"), nobody, nord)
	// Bruna works for D'Amico: nobody checks the contact against the company.
	s.ok(bruno, agent, "create-opportunity-tool", m{"name": "Contatto di un'altra azienda", "company_id": nord, "contact_id": bruna})
	for _, entity := range []string{"task", "note"} {
		s.begin("create-" + entity + "-links")
		link(some, entity, "company_ids", l{}, l{nord, nord}, l{nord, s.id("companies", "Rossi Srl"), s.id("companies", "Vuota Spa")}, m{"a": nord})
		link(some, entity, "opportunity_ids", l{deal})
		link(refused, entity, "company_ids", nil, nord, l{gone}, l{nobody}, l{bruna}, l{nord, gone}, l{nil}, l{""}, l{strings.ToUpper(nord)}, l{12})
		link(refused, entity, "people_ids", l{s.id("people", "Persona Cancellata")})
		link(refused, entity, "opportunity_ids", l{s.id("opportunities", "Trattativa 19")})
	}
	s.begin("create-task-assignees")
	link(some, "task", "assignee_ids", l{s.user(elena)}, l{s.user(elena), s.user(elena)}, l{}, l{owner})
	link(refused, "task", "assignee_ids", nil, l{nobody}, l{s.user(elena), nobody}, s.user(elena), l{nil})
	// A note is assigned to nobody: the argument is not declared.
	link(some, "note", "assignee_ids", l{s.user(elena)})
}

// stranger is a user of Relaticle's that is in no workspace.
const stranger = "01mawjrzdwa0mnnmdppp4r1zzz"

// createByNoCallOfAuras are the two cases that only a database touched by hand has.
func (s *scenarios) createByNoCallOfAuras() {
	s.begin("create-encrypted", `UPDATE custom_fields SET settings = (settings::jsonb || '{"encrypted":true}')::json
		WHERE entity_type = 'company' AND code IN ('settore', 'indirizzo', 'profilo') OR entity_type = 'people' AND code IN ('emails', 'job_title')`)
	s.ok(anna, nil, "create-company-tool", m{"name": "Segreta Srl", "custom_fields": m{"settore": "Segreto", "indirizzo": "Via Segreta 1", "profilo": "<p>Segreto</p>"}})
	s.ok(anna, nil, "create-company-tool", m{"name": "Vuota e segreta Srl", "custom_fields": m{"settore": nil}})
	s.ok(anna, nil, "create-people-tool", m{"name": "Segreta", "custom_fields": m{"job_title": "Segreto"}})
	// A list that is encrypted breaks.
	s.refuse(anna, nil, "create-people-tool", m{"name": "Segreta", "custom_fields": m{"emails": l{"segreta@esempio.example"}}})

	s.begin("create-outside-the-workspace", `INSERT INTO users (id, name, email) VALUES ('`+stranger+`', 'Fuori Squadra', 'fuori@aura-misura.test')`)
	s.refuse(anna, nil, "create-company-tool", m{"name": "Prova Srl", "account_owner_id": stranger})
	s.refuse(anna, nil, "create-task-tool", m{"title": "Prova", "assignee_ids": l{s.user(anna), stranger}})
}

// taskFields asks the settings for a task's field: the summary and "my tasks" count on `due_date`, so
// whether it can be hidden matters.
func (s *scenarios) taskFields() {
	s.begin("settings-hide-a-due-date")
	s.refuse(anna, nil, http.MethodPatch+" /api/v1/aura/fields/task/"+s.scalar("SELECT id FROM custom_fields WHERE entity_type = 'task' AND code = 'due_date'"), m{"active": false})
}
