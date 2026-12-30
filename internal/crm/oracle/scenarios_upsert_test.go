//go:build crm_oracle

package oracle

import (
	"maps"
	"strings"
)

// upsert is one row of an import as Aura sends it (internal/agent/mcptools/crm_upsert.go): matched on the
// field the entity's records do not share, with merge always true.
func (s *scenarios) upsert(want outcome, by person, entity, value string, body m) {
	field := map[string]string{"people": "emails", "companies": "domains"}[entity]
	sent := m{"match": m{"field": field, "value": value}, "merge": true}
	maps.Copy(sent, body)
	s.add(want, by, nil, "POST /api/v1/"+entity+"/upsert", sent)
}

func (s *scenarios) upserts() {
	contact := func(want outcome, by person, value string, body m) { s.upsert(want, by, "people", value, body) }
	firm := func(want outcome, by person, value string, body m) { s.upsert(want, by, "companies", value, body) }
	emails := func(values ...any) m { return m{"emails": l(values)} }
	domains := func(values ...any) m { return m{"domains": l(values)} }

	s.begin("upsert-a-new-person-then-again")
	whole := m{"name": "Nuova Importata", "company_id": s.id("companies", "Acme Nord"), "custom_fields": m{
		"emails": l{"nuova@importata.example", "seconda@importata.example"}, "phone_number": l{"+39 02 7654321"}, "job_title": "Tecnica", "compleanno": "1991-02-03",
	}}
	contact(some, anna, "nuova@importata.example", whole)
	contact(some, anna, "nuova@importata.example", whole)
	contact(some, bruno, "seconda@importata.example", m{"name": "Nuova Importata", "custom_fields": m{"emails": l{"seconda@importata.example"}, "job_title": "Direttrice"}})

	s.begin("upsert-without-the-matched-field-in-the-body")
	contact(some, anna, "solo.chiave@importata.example", m{"name": "Solo Chiave"})
	contact(some, anna, "solo.chiave@importata.example", m{"name": "Solo Chiave", "custom_fields": m{"job_title": "Tecnico"}})
	firm(some, anna, "solo-chiave.example", m{"name": "Solo Chiave Srl"})
	firm(some, anna, "solo-chiave.example", m{"name": "Solo Chiave Srl", "custom_fields": m{"dipendenti": 2}})
	// The value it was matched on is not kept, so the same row again meets the record as another's.
	other := m{"name": "Altra Lista", "custom_fields": emails("altra@importata.example")}
	contact(some, anna, "chiave@importata.example", other)
	contact(refused, anna, "chiave@importata.example", other)

	s.begin("upsert-an-email-in-other-letters")
	contact(some, carla, "ada.esempio@agora.example", m{"name": "Ada Esempio", "custom_fields": emails("ada.esempio@agora.example")})
	contact(some, carla, "Bruna@Damico.example", m{"name": "Bruna Prova", "custom_fields": emails("Bruna@Damico.example")})

	s.begin("upsert-merges-lists")
	contact(some, anna, "ada@posta.example", m{"name": "Ada Esempio", "custom_fields": m{"emails": l{"ada@posta.example", "ada.nuova@posta.example"}, "phone_number": l{"+39 02 7654321"}, "linkedin": l{"https://linkedin.example/in/altra"}}})
	contact(some, anna, "ada@posta.example", m{"name": "Ada Esempio", "custom_fields": m{"emails": l{"ada@posta.example", "ada.nuova@posta.example"}}})
	contact(some, anna, "ada@posta.example", m{"name": "Ada Rinominata", "custom_fields": m{"emails": l{}, "job_title": nil}})
	firm(some, anna, "agora.example", m{"name": "Società Àgorà & Figli", "custom_fields": m{
		"domains": l{"agora.example", "agora-tre.example"}, "etichette": l{"fiera", "vip"}, "interessi": l{"Quadri"}, "certificazioni": l{}, "sito": l{"https://agora-tre.example"},
		"centralino": l{"+39 02 7654321"}, "email_amministrazione": l{"altra@agora.example"}, "zona": "Sud",
	}})

	// "Zoë Müller" has five emails and Ada one phone, as many as a form lets them have.
	s.begin("upsert-merges-past-the-limit")
	contact(some, anna, "zoe1@acme-nord.example", m{"name": "Zoë Müller", "custom_fields": emails("zoe1@acme-nord.example", "zoe6@acme-nord.example")})
	zoe, six := s.id("people", "Zoë Müller"), emails("zoe1@acme-nord.example", "zoe2@acme-nord.example", "zoe3@acme-nord.example", "zoe4@acme-nord.example", "zoe5@acme-nord.example", "zoe6@acme-nord.example")
	s.refuse(anna, nil, updatePerson, m{"id": zoe, "custom_fields": six})
	s.ok(anna, nil, updatePerson, m{"id": zoe, "custom_fields": m{"job_title": "Altro"}})
	contact(some, anna, "ada@posta.example", m{"name": "Ada Esempio", "custom_fields": m{"phone_number": l{"+39 02 7654321"}}})
	s.refuse(anna, nil, updatePerson, m{"id": s.id("people", "Ada Esempio"), "custom_fields": m{"phone_number": l{"+3902123456", "+39027654321"}}})

	s.begin("upsert-a-value-of-two-records")
	s.ok(anna, nil, "create-people-tool", m{"name": "Doppia Uno", "custom_fields": emails("doppia@importata.example")})
	s.ok(anna, nil, "create-people-tool", m{"name": "Doppia Due", "custom_fields": emails("Doppia@importata.example")})
	contact(refused, anna, "doppia@importata.example", m{"name": "Doppia", "custom_fields": emails("doppia@importata.example")})
	contact(refused, anna, "DOPPIA@importata.example", m{"name": "Doppia"})

	s.begin("upsert-clashes-with-another-record")
	contact(refused, bruno, "ada@posta.example", m{"name": "Ada Esempio", "custom_fields": emails("ada@posta.example", "bruna@damico.example")})
	contact(refused, bruno, "mai.vista@importata.example", m{"name": "Mai Vista", "custom_fields": emails("mai.vista@importata.example", "bruna@damico.example")})
	contact(some, bruno, "mai.vista@importata.example", m{"name": "Mai Vista", "custom_fields": emails("mai.vista@importata.example", "Bruna@damico.example")})
	firm(refused, bruno, "damico.example", m{"name": "D'Amico Impianti", "custom_fields": domains("damico.example", "agora.example")})

	s.begin("upsert-a-deleted-record")
	contact(some, bruno, "persona25@esempio.example", m{"name": "Persona Cancellata", "custom_fields": emails("persona25@esempio.example")})
	firm(some, bruno, "cancellata.example", m{"name": "Cancellata Srl"})

	s.begin("upsert-a-domain-in-other-forms")
	for _, domain := range []string{"damico.example", "DAMICO.example", "www.damico.example", "https://www.damico.example/chi-siamo", "damico.example/"} {
		firm(some, dario, domain, m{"name": "D'Amico Impianti", "custom_fields": domains(domain)})
	}
	// An address is found by its domain, and refused as one.
	firm(some, dario, "mario@damico.example", m{"name": "D'Amico Impianti"})
	firm(refused, dario, "mario@nuova-posta.example", m{"name": "Nuova Posta Srl"})
	firm(some, dario, "https://www.nuova-forma.example/a", m{"name": "Nuova Forma Srl"})
	firm(some, dario, "sotto.damico.example", m{"name": "Sotto Srl", "custom_fields": domains("sotto.damico.example")})

	s.begin("upsert-refused")
	contact(refused, elena, "non un indirizzo", m{"name": "Prova"})
	contact(refused, elena, "valida@importata.example", m{})
	contact(refused, elena, "valida@importata.example", m{"name": ""})
	contact(refused, elena, "valida@importata.example", m{"name": strings.Repeat("x", 256)})
	contact(refused, elena, "valida@importata.example", m{"name": "Prova", "custom_fields": m{"fax": "1"}})
	contact(refused, elena, "valida@importata.example", m{"name": "Prova", "custom_fields": m{"soprannome": "x"}})
	contact(refused, elena, "valida@importata.example", m{"name": "Prova", "custom_fields": m{"phone_number": l{"335 0000000"}, "compleanno": "31/12/1980"}})
	contact(refused, elena, "valida@importata.example", m{"name": "Prova", "company_id": s.id("companies", "Cancellata Srl")})
	contact(refused, elena, "valida@importata.example", m{"name": "Prova", "company_id": nobody})
	firm(refused, elena, "localhost", m{"name": "Prova Srl"})
	firm(refused, elena, "damico.example", m{"custom_fields": m{"dipendenti": 9}})
	firm(refused, elena, "damico.example", m{"name": "D'Amico Impianti", "custom_fields": m{"dipendenti": "9,5"}})

	s.begin("upsert-keeps-what-the-file-lacks")
	firm(some, dario, "damico.example", m{"name": "D'Amico Impianti", "custom_fields": m{"dipendenti": 8}})
	firm(some, dario, "damico.example", m{"name": "D'Amico Impianti", "account_owner_id": nil, "custom_fields": m{"dipendenti": nil, "settore": ""}})
	contact(some, dario, "bruna@damico.example", m{"name": "Bruna Prova", "company_id": s.id("companies", "Acme Nord")})
	// The route takes the blanks away and an empty text for none; the tools do neither.
	s.begin("upsert-blanks-at-the-edges")
	firm(some, dario, "bordi.example", m{"name": "  Bordi Srl ", "custom_fields": m{"settore": "  ai bordi  ", "indirizzo": "   ", "etichette": l{" vip "}, "zona": ""}})
	firm(some, dario, "bordi.example", m{"name": "Bordi Srl"})
	s.begin("upsert-an-owner")
	firm(some, dario, "padrone.example", m{"name": "Con Padrone Srl", "account_owner_id": s.user(elena)})
	firm(some, dario, "padrone.example", m{"name": "Con Padrone Srl", "account_owner_id": nobody})
}
