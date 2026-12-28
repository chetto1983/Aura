//go:build crm_oracle

package oracle

import (
	"encoding/json"
	"strings"
)

const (
	updateCompany = "update-company-tool"
	updatePerson  = "update-people-tool"
	updateDeal    = "update-opportunity-tool"
	updateTask    = "update-task-tool"
	updateNote    = "update-note-tool"
)

func (s *scenarios) updates() {
	s.updateFields()
	s.updateNothing()
	s.updateToEmpty()
	s.updateReferences()
	s.updateUnique()
	s.updateHistory()
}

func (s *scenarios) updateFields() {
	agora, ada := s.id("companies", "Società Àgorà & Figli"), s.id("people", "Ada Esempio")
	deal, task, note := s.id("opportunities", "Trattativa 01"), s.id("tasks", "Fra tre giorni"), s.id("notes", "Riunione con Àgorà")

	s.begin("update-one-field")
	s.ok(anna, nil, updateCompany, m{"id": agora, "name": "Società Àgorà"})
	s.ok(bruno, agent, updateCompany, m{"id": agora, "custom_fields": m{"dipendenti": 44}})
	s.ok(carla, worker, updatePerson, m{"id": ada, "custom_fields": m{"job_title": "Direttrice acquisti"}})
	s.ok(dario, nil, updateDeal, m{"id": deal, "custom_fields": m{"amount": 0.25}})
	s.ok(elena, agent, updateTask, m{"id": task, "title": "Fra tre giorni, forse"})
	s.ok(elena, nil, updateNote, m{"id": note, "custom_fields": m{"body": "<p>Riscritta</p>"}})

	s.begin("update-every-field-of-a-company")
	s.ok(anna, nil, updateCompany, m{"id": agora, "name": "Àgorà Nuova", "account_owner_id": s.user(elena), "custom_fields": m{
		"icp": false, "domains": l{"agora-nuova.example"}, "linkedin": l{"https://linkedin.example/company/nuova"}, "settore": "Altro", "indirizzo": "Via Nuova 3", "profilo": "<p>Nuovo</p>",
		"dipendenti": 50, "fatturato": 2000.5, "cliente_dal": "2024-01-02", "ultima_visita": "2026-10-01T08:00:00Z", "fornitore": true, "contratto_firmato": false, "colore": "#000000",
		"email_amministrazione": l{"nuova@agora.example"}, "centralino": l{"+39 02 7654321"}, "sito": l{"https://agora-nuova.example"}, "etichette": l{"mai vista"}, "zona": "Sud",
		"pagamento": "Carta", "dimensione": "Grande", "interessi": l{"Cavi"}, "certificazioni": l{"ISO 9001"},
	}})

	s.begin("update-a-deal-through-the-stages")
	s.ok(bruno, nil, updateDeal, m{"id": deal, "custom_fields": m{"stage": s.option("opportunity", "stage", "Chiusa vinta")}})
	s.ok(bruno, agent, updateDeal, m{"id": deal, "custom_fields": m{"stage": "Chiusa persa"}}) //nolint:misspell // Italian.
	s.refuse(bruno, agent, updateDeal, m{"id": deal, "custom_fields": m{"stage": "Closed Won"}})
	// The deal whose stage was deleted: another field alone, then the lost stage sent again.
	lost := s.id("opportunities", "Trattativa 26")
	s.ok(bruno, nil, updateDeal, m{"id": lost, "custom_fields": m{"amount": 11}})
	s.refuse(bruno, nil, updateDeal, m{"id": lost, "custom_fields": m{"stage": s.lostStage()}})
	s.ok(bruno, nil, updateDeal, m{"id": lost, "custom_fields": m{"stage": "Prospezione"}})

	s.begin("update-a-task-to-done")
	s.ok(anna, nil, updateTask, m{"id": task, "custom_fields": m{"status": s.option("task", "status", "Completata")}})
	s.ok(anna, agent, updateTask, m{"id": task, "custom_fields": m{"status": "Da fare", "due_date": "2027-02-01"}})

	// "Élodie Campione" has no value of any field.
	s.begin("update-a-record-without-values")
	s.ok(carla, nil, updatePerson, m{"id": s.id("people", "Élodie Campione"), "custom_fields": m{"job_title": "Prima"}})
	s.ok(carla, nil, updateCompany, m{"id": s.id("companies", "Vuota Spa"), "custom_fields": m{"icp": false}})
	s.ok(carla, nil, updateCompany, m{"id": s.id("companies", "Vuota Spa"), "custom_fields": m{"dipendenti": nil}})

	s.begin("update-refused")
	s.refuse(anna, agent, updateCompany, m{"id": agora, "name": "Non salvata", "custom_fields": m{"dipendenti": "tanti"}})
	s.refuse(anna, agent, updateCompany, m{"id": agora, "custom_fields": m{"dipendenti": 45, "etichette": l{"nuova"}, "zona": "Ovest"}})
	s.refuse(anna, agent, updateCompany, m{"id": agora, "custom_fields": m{"vecchio_codice": "C-0002"}})
	s.refuse(anna, agent, updateCompany, m{"id": agora, "custom_fields": m{"fax": "02"}})
	for _, name := range []any{nil, strings.Repeat("x", 256), 12} {
		s.refuse(anna, agent, updateCompany, m{"id": agora, "name": name})
	}
	for _, fields := range []any{nil, "job_title", l{"job_title"}} {
		s.refuse(anna, agent, updateCompany, m{"id": agora, "custom_fields": fields})
	}
	for _, id := range []any{nil, "", nobody, ada, strings.ToUpper(agora), " " + agora, 12, s.id("companies", "Cancellata Srl")} {
		s.refuse(bruno, agent, updateCompany, m{"id": id, "name": "Prova"})
	}
	s.refuse(bruno, agent, updateCompany, m{"name": "Senza id"})
	s.refuse(bruno, agent, updateNote, m{"id": s.id("notes", "Nota cancellata"), "title": "Prova"})

	// A name is needed to create a record, and can be emptied afterwards.
	s.begin("update-a-name-to-empty")
	s.ok(anna, agent, updateCompany, m{"id": agora, "name": "  "})
	s.ok(anna, agent, updateCompany, m{"id": agora, "name": ""})
	s.ok(anna, nil, updateTask, m{"id": task, "title": ""})

	s.begin("update-arguments-nobody-declared")
	s.ok(bruno, agent, updateCompany, m{"id": agora, "creation_source": "web", "creator_id": s.user(anna), "partita_iva": "1"})
	s.ok(bruno, agent, updateCompany, m{"id": agora, "title": "Non è il nome"})
}

// updateNothing sends what the record already holds.
func (s *scenarios) updateNothing() {
	agora, note := s.id("companies", "Società Àgorà & Figli"), s.id("notes", "Riunione con Àgorà")
	s.begin("update-with-nothing")
	s.ok(anna, nil, updateCompany, m{"id": agora})
	s.ok(anna, agent, updateCompany, m{"id": agora, "custom_fields": m{}})
	s.ok(anna, agent, updateNote, m{"id": note})

	// Each as it is kept, then as somebody else would write it.
	s.begin("update-with-the-same-values")
	s.ok(anna, nil, updateCompany, m{"id": agora, "name": "Società Àgorà & Figli", "account_owner_id": s.user(bruno), "custom_fields": m{
		"icp": true, "domains": l{"agora.example"}, "settore": "Quadri elettrici", "dipendenti": 43, "fatturato": 1234567.89, "contratto_firmato": true, "colore": "#0A80EA",
		"zona": s.option("company", "zona", "Centro"), "pagamento": "Bonifico", "interessi": l{s.option("company", "interessi", "Luci")}, "etichette": l{"Cliente", "vip", "2026"},
		"dimensione": s.option("company", "dimensione", "Media"), "certificazioni": l{s.option("company", "certificazioni", "ISO 9001"), s.option("company", "certificazioni", "ISO 14001")},
	}})
	for _, one := range []m{
		{"name": " Società Àgorà & Figli "}, {"custom_fields": m{"dipendenti": "43"}}, {"custom_fields": m{"dipendenti": json.Number("43.0")}}, {"custom_fields": m{"fatturato": "1234567.89"}},
		{"custom_fields": m{"domains": l{"https://www.AGORA.example/"}}}, {"custom_fields": m{"zona": "centro"}}, {"custom_fields": m{"certificazioni": l{"ISO 14001", "ISO 9001"}}},
		{"custom_fields": m{"etichette": l{"2026", "vip", "Cliente"}}}, {"custom_fields": m{"etichette": l{"cliente", "VIP", "2026"}}}, {"custom_fields": m{"colore": "#0a80ea"}},
		{"custom_fields": m{"centralino": l{"+39 (0)2 123456"}}}, {"custom_fields": m{"email_amministrazione": l{"conti@agora.example"}}}, {"custom_fields": m{"profilo": "<p>Nuovo <em>testo</em></p>"}},
		{"custom_fields": m{"indirizzo": "Via Prova 1\n20100 Milano"}}, {"custom_fields": m{"sito": l{"agora.example/Prodotti"}}},
	} {
		one["id"] = agora
		s.ok(bruno, agent, updateCompany, one)
	}
	task := s.id("tasks", "Fra due mesi")
	s.begin("update-a-moment-written-another-way")
	s.ok(carla, nil, updateTask, m{"id": task, "custom_fields": m{"due_date": "2027-03-01T10:00:00Z"}})
	s.ok(carla, nil, updateTask, m{"id": task, "custom_fields": m{"due_date": "2027-03-01T11:00:00+01:00"}})
	s.ok(carla, nil, updateTask, m{"id": task, "custom_fields": m{"due_date": "2027-03-01"}})
	s.ok(carla, nil, updateTask, m{"id": task, "custom_fields": m{"due_date": "2027-03-01T00:00:00Z"}})
	s.begin("update-a-text-read-and-sent-back")
	s.ok(carla, agent, updateNote, m{"id": note, "custom_fields": m{"body": "Con D'Amico & **figli**"}})
	s.ok(carla, agent, updateNote, m{"id": note, "custom_fields": m{"body": "Con D'Amico & **figli**"}})
	s.ok(carla, nil, updateNote, m{"id": note, "custom_fields": m{"body": "<p>Con D&#039;Amico &amp; <strong>figli</strong></p>"}})
	s.ok(carla, nil, updateNote, m{"id": note, "custom_fields": m{"body": "<p>Con D'Amico &amp; <strong>figli</strong></p>"}})
	s.begin("update-one-value-among-the-same")
	s.ok(bruno, agent, updateCompany, m{"id": agora, "name": "Società Àgorà & Figli", "custom_fields": m{"dipendenti": 43, "settore": "Quadri", "zona": "Centro"}})
}

func (s *scenarios) updateToEmpty() {
	agora := s.id("companies", "Società Àgorà & Figli")
	fields := []string{"icp", "domains", "linkedin", "settore", "indirizzo", "profilo", "dipendenti", "fatturato", "cliente_dal", "ultima_visita", "fornitore", "contratto_firmato", "colore",
		"email_amministrazione", "centralino", "sito", "etichette", "zona", "pagamento", "dimensione", "interessi", "certificazioni"}
	all := m{}
	for _, field := range fields {
		all[field] = nil
	}
	s.begin("update-every-field-to-null")
	s.ok(anna, nil, updateCompany, m{"id": agora, "custom_fields": all})
	s.ok(anna, nil, updateCompany, m{"id": agora, "custom_fields": all})
	s.begin("update-fields-to-an-empty-text")
	for _, field := range []string{"settore", "dipendenti", "cliente_dal", "zona", "profilo", "etichette", "domains"} {
		s.ok(bruno, agent, updateCompany, m{"id": agora, "custom_fields": m{field: ""}})
	}
	s.begin("update-lists-to-an-empty-list")
	for _, field := range []string{"domains", "email_amministrazione", "centralino", "sito", "etichette", "interessi", "certificazioni"} {
		s.ok(bruno, agent, updateCompany, m{"id": agora, "custom_fields": m{field: l{}}})
	}
	s.begin("update-choices-emptied-by-null-and-chosen-again")
	s.ok(bruno, nil, updateCompany, m{"id": agora, "custom_fields": m{"zona": nil}})
	s.ok(bruno, nil, updateCompany, m{"id": agora, "custom_fields": m{"zona": "Nord"}})
	// The payment of "Rossi Srl" is an empty text in the rows.
	s.ok(bruno, nil, updateCompany, m{"id": s.id("companies", "Rossi Srl"), "custom_fields": m{"pagamento": nil}})
}

func (s *scenarios) updateReferences() {
	ada, deal := s.id("people", "Ada Esempio"), s.id("opportunities", "Trattativa 01")
	nord, gone := s.id("companies", "Acme Nord"), s.id("companies", "Cancellata Srl")
	s.begin("update-company-owner")
	agora := s.id("companies", "Società Àgorà & Figli")
	s.ok(anna, nil, updateCompany, m{"id": agora, "account_owner_id": nil})
	s.ok(anna, nil, updateCompany, m{"id": agora, "account_owner_id": s.user(carla)})
	s.refuse(anna, nil, updateCompany, m{"id": agora, "account_owner_id": nobody})
	s.refuse(anna, nil, updateCompany, m{"id": agora, "account_owner_id": ""})

	s.begin("update-company-of-a-person")
	s.ok(bruno, agent, updatePerson, m{"id": ada, "company_id": nord})
	s.ok(bruno, agent, updatePerson, m{"id": ada, "company_id": nord})
	for _, id := range []any{gone, nobody, ada} {
		s.refuse(bruno, agent, updatePerson, m{"id": ada, "company_id": id})
	}
	s.ok(bruno, agent, updatePerson, m{"id": ada, "company_id": nil})
	s.refuse(bruno, agent, updatePerson, m{"id": ada, "company_id": ""})
	// "Gina Campione" works for the deleted company: a change of another field, then the same company again.
	gina := s.id("people", "Gina Campione")
	s.ok(bruno, nil, updatePerson, m{"id": gina, "custom_fields": m{"job_title": "Altro"}})
	s.refuse(bruno, nil, updatePerson, m{"id": gina, "name": "Gina Campione", "company_id": gone})

	s.begin("update-company-and-contact-of-a-deal")
	s.ok(bruno, agent, updateDeal, m{"id": deal, "company_id": nord, "contact_id": ada})
	s.refuse(bruno, agent, updateDeal, m{"id": deal, "company_id": nord, "contact_id": s.id("people", "Persona Cancellata")})
	s.ok(bruno, agent, updateDeal, m{"id": deal, "contact_id": nil})
	s.ok(bruno, agent, updateDeal, m{"id": deal, "company_id": nil})

	task, note := s.id("tasks", "Fra tre giorni"), s.id("notes", "Riunione con Àgorà")
	s.begin("update-links-of-a-task")
	s.ok(anna, agent, updateTask, m{"id": task, "assignee_ids": l{s.user(elena)}})
	s.ok(anna, agent, updateTask, m{"id": task, "assignee_ids": l{s.user(elena)}})
	s.ok(anna, agent, updateTask, m{"id": task, "assignee_ids": l{}, "company_ids": l{nord, agora}})
	s.refuse(anna, agent, updateTask, m{"id": task, "assignee_ids": nil, "company_ids": nil})
	s.ok(anna, agent, updateTask, m{"id": task, "title": "Solo il titolo", "people_ids": l{}})
	s.refuse(anna, agent, updateTask, m{"id": task, "title": "Non salvato", "assignee_ids": l{nobody}})
	s.refuse(anna, agent, updateTask, m{"id": task, "company_ids": l{nord, gone}})
	s.refuse(anna, agent, updateTask, m{"id": task, "company_ids": nord})
	s.begin("update-links-of-a-note")
	s.ok(anna, agent, updateNote, m{"id": note, "company_ids": l{nord}, "people_ids": l{ada}})
	s.ok(anna, agent, updateNote, m{"id": note, "company_ids": l{nord}, "opportunity_ids": l{}})
	s.refuse(anna, agent, updateNote, m{"id": note, "company_ids": l{ada}})
	// "Di un'azienda cancellata" is linked to the deleted company and to Acme Nord.
	other := s.id("notes", "Di un'azienda cancellata")
	s.ok(anna, agent, updateNote, m{"id": other, "company_ids": l{nord}})
	s.ok(anna, agent, updateNote, m{"id": s.id("notes", "Di una persona cancellata"), "people_ids": l{}})
}

func (s *scenarios) updateUnique() {
	ada, bruna := s.id("people", "Ada Esempio"), s.id("people", "Bruna Prova")
	s.begin("update-emails")
	s.ok(anna, nil, updatePerson, m{"id": ada, "custom_fields": m{"emails": l{"Ada.Esempio@Agora.example", "ada@posta.example"}}})
	s.ok(anna, nil, updatePerson, m{"id": ada, "custom_fields": m{"emails": l{"ada.esempio@agora.example", "ada@posta.example"}}})
	s.ok(anna, nil, updatePerson, m{"id": ada, "custom_fields": m{"emails": l{"ada@posta.example"}}})
	s.refuse(anna, nil, updatePerson, m{"id": ada, "custom_fields": m{"emails": l{"ada@posta.example", "bruna@damico.example"}}})
	s.ok(anna, nil, updatePerson, m{"id": ada, "custom_fields": m{"emails": l{"ada@posta.example", "Bruna@damico.example"}}})
	s.ok(anna, agent, updatePerson, m{"id": bruna, "custom_fields": m{"emails": l{"bruna@damico.example"}, "job_title": "Direttrice generale"}})
	s.begin("update-domains")
	agora := s.id("companies", "Società Àgorà & Figli")
	s.refuse(anna, nil, updateCompany, m{"id": agora, "custom_fields": m{"domains": l{"agora.example", "www.damico.example"}}})
	s.ok(anna, nil, updateCompany, m{"id": agora, "custom_fields": m{"domains": l{"agora.example", "agora-figli.example"}}})
	s.ok(anna, nil, updateCompany, m{"id": agora, "custom_fields": m{"domains": l{"agora-figli.example", "agora.example"}}})
}

// updateHistory reads back what the writes left, as the cockpit shows it. The record is the scenario's own:
// the tool answers for the days before now, and what the rows hold gets older.
func (s *scenarios) updateHistory() {
	const deal = "<id 1>"
	s.begin("update-then-its-history")
	s.ok(anna, nil, "create-opportunity-tool", m{"name": "Trattativa nuova", "custom_fields": m{"stage": "Prospezione"}})
	s.ok(bruno, agent, updateDeal, m{"id": deal, "name": "Trattativa rinominata", "company_id": s.id("companies", "Acme Nord"), "custom_fields": m{"stage": "Qualificazione", "amount": 5}})
	s.ok(carla, nil, updateDeal, m{"id": deal, "company_id": nil, "custom_fields": m{"amount": nil}})
	s.ok(anna, nil, "get-opportunity-tool", m{"id": deal, "include": l{"company", "contact"}})
	s.ok(anna, nil, "list-activity-tool", m{"record_type": "opportunity", "record_id": deal, "days": 30})
}

const (
	attachNote = "attach-note-to-entities-tool"
	detachNote = "detach-note-from-entities-tool"
	attachTask = "attach-task-to-entities-tool"
	detachTask = "detach-task-from-entities-tool"
)

func (s *scenarios) links() {
	note, task := s.id("notes", "Nota sola, corretta"), s.id("tasks", "Senza scadenza")
	nord, rossi, gone := s.id("companies", "Acme Nord"), s.id("companies", "Rossi Srl"), s.id("companies", "Cancellata Srl")
	ada, deal := s.id("people", "Ada Esempio"), s.id("opportunities", "Trattativa 01")
	for _, side := range []struct{ name, attach, detach, id string }{{"note", attachNote, detachNote, note}, {"task", attachTask, detachTask, task}} {
		s.begin("link-" + side.name + "-added-twice-and-removed-twice")
		s.ok(bruno, agent, side.attach, m{"id": side.id, "company_ids": l{nord, rossi}, "people_ids": l{ada}, "opportunity_ids": l{deal}})
		s.ok(bruno, agent, side.attach, m{"id": side.id, "company_ids": l{nord}})
		s.ok(bruno, nil, side.attach, m{"id": side.id, "company_ids": l{nord, s.id("companies", "Vuota Spa"), nord}})
		s.ok(bruno, agent, side.detach, m{"id": side.id, "company_ids": l{nord}, "people_ids": l{ada}})
		s.ok(bruno, agent, side.detach, m{"id": side.id, "company_ids": l{nord}})
		s.ok(bruno, agent, side.detach, m{"id": side.id, "company_ids": l{rossi, nord}})

		s.begin("link-" + side.name + "-to-nothing")
		s.ok(bruno, agent, side.attach, m{"id": side.id, "company_ids": l{}})
		s.ok(bruno, agent, side.detach, m{"id": side.id, "company_ids": l{}})

		s.begin("link-" + side.name + "-refused")
		for _, tool := range []string{side.attach, side.detach} {
			for _, ids := range []any{l{gone}, l{nobody}, l{ada}, l{nord, gone}, nord, l{nil}} {
				s.refuse(carla, agent, tool, m{"id": side.id, "company_ids": ids})
			}
			for _, id := range []any{nobody, nord, nil, strings.ToUpper(side.id)} {
				s.refuse(carla, agent, tool, m{"id": id, "company_ids": l{nord}})
			}
			s.refuse(carla, agent, tool, m{"id": side.id})
			s.refuse(carla, agent, tool, m{"company_ids": l{nord}})
		}
	}
	s.begin("link-to-a-deleted-note-or-task")
	s.refuse(carla, agent, attachNote, m{"id": s.id("notes", "Nota cancellata"), "company_ids": l{nord}})
	s.refuse(carla, agent, detachTask, m{"id": s.id("tasks", "Attività cancellata"), "assignee_ids": l{s.user(anna)}})
	s.begin("link-assignees")
	s.ok(carla, agent, attachTask, m{"id": task, "assignee_ids": l{s.user(anna), s.user(elena)}})
	s.refuse(carla, agent, attachTask, m{"id": task, "assignee_ids": l{nobody}})
	s.ok(carla, agent, detachTask, m{"id": task, "assignee_ids": l{s.user(anna), s.user(bruno)}})
	// Refused when it is added, not when it is taken away.
	s.ok(carla, agent, detachTask, m{"id": task, "assignee_ids": l{nobody}})
	s.begin("link-assignees-of-a-note")
	s.refuse(carla, agent, attachNote, m{"id": note, "assignee_ids": l{s.user(anna)}})
	// The link to the deleted company is there already.
	s.begin("link-removed-from-a-deleted-record")
	s.refuse(carla, agent, detachNote, m{"id": s.id("notes", "Di un'azienda cancellata"), "company_ids": l{gone}})
}

func (s *scenarios) deletes() {
	rows := []struct{ tool, table, name string }{
		{"company", "companies", "Società Àgorà & Figli"}, {"people", "people", "Ada Esempio"}, {"opportunity", "opportunities", "Trattativa 01"},
		{"task", "tasks", "Fra tre giorni"}, {"note", "notes", "Riunione con Àgorà"},
	}
	for i, one := range rows {
		s.begin("delete-" + one.tool + "-twice")
		remove, args := "delete-"+one.tool+"-tool", m{"id": s.id(one.table, one.name)}
		by, headers := askers[i], []map[string]string{nil, agent, worker, nil, agent}[i]
		s.ok(by, headers, remove, args)
		s.refuse(by, headers, remove, args)
		s.refuse(by, headers, "get-"+one.tool+"-tool", args)
	}
	s.begin("delete-refused")
	for _, id := range []any{nobody, s.id("people", "Ada Esempio"), nil, "", strings.ToUpper(s.id("companies", "Acme Nord")), 12} {
		s.refuse(anna, agent, "delete-company-tool", m{"id": id})
	}
	s.refuse(anna, agent, "delete-company-tool", m{})

	s.begin("delete-a-company-then-its-people-and-deals")
	damico := s.id("companies", "D'Amico Impianti")
	s.ok(bruno, agent, "delete-company-tool", m{"id": damico})
	s.ok(anna, nil, "get-people-tool", m{"id": s.id("people", "Bruna Prova"), "include": l{"company"}})
	s.ok(anna, nil, "get-opportunity-tool", m{"id": s.id("opportunities", "Trattativa 01"), "include": l{"company"}})
	s.ok(anna, nil, "get-note-tool", m{"id": s.id("notes", "Telefonata 01"), "include": l{"companies"}})
	// Its domain is free again.
	s.ok(anna, nil, "create-company-tool", m{"name": "D'Amico Impianti", "custom_fields": m{"domains": l{"damico.example"}}})
	s.begin("delete-with-arguments-nobody-declared")
	s.ok(carla, agent, "delete-note-tool", m{"id": s.id("notes", "Telefonata 01"), "force": true})
}
