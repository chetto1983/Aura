//go:build crm_oracle

package oracle

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"unicode/utf8"
)

// longName is exactly as long as Relaticle lets a name be.
var longName = strings.Repeat("Lunghissima àè ", 16) + "Fine del nome 1"

const hostileHTML = `<p>Testo <strong>forte</strong><script>alert(1)</script><img src=x onerror="alert(2)">` +
	`<a href="javascript:alert(3)">link</a> <a href="https://esempio.example/a?b=1&amp;c=2">buono</a></p>`

// stages are the pipeline as the seed names it, in its order.
var stages = []string{
	"Prospezione", "Qualificazione", "Analisi delle esigenze", "Proposta di valore", "Identificazione dei decisori",
	"Analisi della percezione", "Proposta/Preventivo", "Negoziazione/Revisione", "Chiusa vinta", "Chiusa persa", //nolint:misspell // Italian.
}

func (d *dataset) makeRecords() {
	d.t.Helper()
	if n := utf8.RuneCountInString(longName); n != 255 {
		d.t.Fatalf("the long name has %d characters", n)
	}
	d.makeCompanies()
	d.makePeople()
	d.makeDeals()
	d.makeTasks()
	d.makeNotes()
	// Relaticle's own REST, which Aura uses for its imports alone: a deal, a task and a note of source `api`.
	d.keep("opportunity", "api", at(d.rest(carla, http.MethodPost, "opportunities", m{"name": "Contratto via API"}, http.StatusCreated), "data.id"))
	d.keep("task", "api", at(d.rest(bruno, http.MethodPost, "tasks", m{"title": "Attività via API"}, http.StatusCreated), "data.id"))
	d.keep("note", "api", at(d.rest(elena, http.MethodPost, "notes", m{"title": "Appunto via API"}, http.StatusCreated), "data.id"))
}

func (d *dataset) makeCompanies() {
	d.t.Helper()
	d.create("company", "agora", m{
		"name": "Società Àgorà & Figli", "account_owner_id": d.user(bruno),
		"custom_fields": m{
			"icp": true, "domains": l{"https://www.Agora.example/chi-siamo", "agora-figli.example"},
			"linkedin": l{"https://linkedin.example/company/Agora"},
			"settore":  "Impianti elettrici", "indirizzo": "Via Prova 1\n20100 Milano", "profilo": "## Chi sono\n- quadri\n- cavi\n\nLavorano **bene** in città",
			"dipendenti": 42, "fatturato": 1234567.89, "cliente_dal": d.day(-400), "ultima_visita": d.day(-3) + "T10:30:00+01:00",
			"fornitore": false, "contratto_firmato": true, "colore": "#0A80EA", "email_amministrazione": l{"Conti@Agora.example"},
			"centralino": l{"+39 02 123456"}, "sito": l{"agora.example/Prodotti"}, "etichette": l{"Cliente", "vip"},
			"zona": "Nord", "pagamento": "Bonifico", "dimensione": "Media", "interessi": l{"Quadri", "Luci"},
			"certificazioni": l{"ISO 9001", "ISO 14001"}, "vecchio_codice": "C-0001",
		},
	})
	d.create("company", "damico", m{"name": "D'Amico Impianti", "account_owner_id": d.user(anna), "custom_fields": m{
		"icp": false, "domains": l{"damico.example"}, "settore": "Cartiere", "dipendenti": 7, "fatturato": 0.1,
		"cliente_dal": d.day(-30), "ultima_visita": d.moment(-1, "23:30"), "fornitore": true, "contratto_firmato": false,
		"etichette": l{"cliente"}, "zona": "Sud", "pagamento": "Carta", "dimensione": "Piccola", "interessi": l{"Cavi"}, "certificazioni": l{"ISO 9001"},
		"email_amministrazione": l{"amministrazione@damico.example"}, "centralino": l{"+44 20 7946 0001"}, "sito": l{"https://www.damico.example"},
	}})
	d.create("company", "percento", m{"name": `100%_ok\`, "custom_fields": m{"dipendenti": 0, "fatturato": 0, "settore": `sconto 50%_netto\`, "zona": "Nord"}})
	d.create("company", "emoji", m{"name": "🚀 Razzo & Co 😀", "custom_fields": m{"dipendenti": -5, "settore": "Spazio 🛰️", "etichette": l{"🚀", "vip"}}})
	d.create("company", "lunga", m{"name": longName, "custom_fields": m{"dipendenti": 1200, "sito": l{"https://lunga.example/a"}, "domains": l{"https://www.via.example/a/b"}}})
	d.create("company", "rossi", m{"name": "Rossi Srl", "account_owner_id": d.user(bruno), "custom_fields": m{"domains": l{"rossi.example"}, "dipendenti": 15, "settore": "", "pagamento": "Carta", "cliente_dal": d.day(-10), "ultima_visita": d.moment(-9, "10:00")}})
	d.create("company", "rossi-minuscola", m{"name": "rossi srl", "custom_fields": m{"dipendenti": 16, "fatturato": 99.5, "sito": l{"https://minuscola.example/a//"}, "etichette": l{"blu chiaro"}}})
	d.create("company", "vuota", m{"name": "Vuota Spa"})
	d.create("company", "nascosta", m{"name": "Solo Codice Vecchio Srl", "custom_fields": m{"vecchio_codice": "C-0009"}})
	d.create("company", "nord", m{"name": "Acme Nord", "account_owner_id": d.user(carla), "custom_fields": m{"icp": true, "domains": l{"acme-nord.example"}, "dipendenti": 250, "sito": l{"https://nord.example/"}, "etichette": l{" blu chiaro "}}})
	d.create("company", "html", m{"name": "<b>Grassetto</b> Srl", "custom_fields": m{"dipendenti": 3, "indirizzo": "<i>Via</i> Corsivo", "sito": l{"https://esempio.example/a_b%20c"}}})
	d.create("company", "cancellata", m{"name": "Cancellata Srl", "custom_fields": m{"domains": l{"cancellata.example"}, "dipendenti": 1}})
	d.keep("company", "zeta", at(d.rest(bruno, http.MethodPost, "companies/upsert", m{
		"match": m{"field": "domains", "value": "zeta.example"}, "merge": true, "name": "Zeta Ferramenta", "custom_fields": m{"icp": false},
	}, http.StatusCreated), "data.id"))
}

var peopleNames = []string{
	"Ada Esempio", "Bruna Prova", "Carlo D'Amico", "Zoë Müller", "Łukasz Esempio", "Nicolò Prova", "Élodie Campione", "Olga Прова",
	"Piero Esempio", "Quinto Prova", "Rita Campione", "Sandro Esempio", "Tea Prova", "Ugo Campione", "Vera Esempio", "Walter Prova",
	"Xenia Campione", "Yuri Esempio", "Zeno Prova", "Alba Campione", "Berto Esempio", "Clara 😀 Prova", "Dina Campione", "Elio Esempio",
	"Fosca Prova", "Persona Cancellata", "Gina Campione", "Ivo Esempio", "Lia Prova", "Mino Campione",
}

func (d *dataset) makePeople() {
	d.t.Helper()
	employers := []string{"agora", "damico", "nord", "rossi", "percento", "emoji", "nord", "lunga"}
	extra := map[int]m{
		0: {
			"emails": l{"Ada.Esempio@Agora.example", "ada@posta.example"}, "phone_number": l{"+39 02 123456"}, "job_title": "Ufficio acquisti",
			"linkedin": l{"https://www.linkedin.example/in/Ada"}, "compleanno": "1980-02-29", "soprannome": "Adina",
		},
		1: {"emails": l{"bruna@damico.example"}, "phone_number": l{"+1 202-555-0101 ext. 12"}, "job_title": "Direttrice", "compleanno": "1975-05-10"},
		2: {"emails": l{"carlo@damico.example"}, "job_title": "Città & Co: 100%_ok\\", "phone_number": l{"+44 20 7946 0018"}, "linkedin": l{"linkedin.example/in/carlo"}, "compleanno": "1990-12-31"},
		3: {"emails": l{"zoe1@acme-nord.example", "zoe2@acme-nord.example", "zoe3@acme-nord.example", "zoe4@acme-nord.example", "zoe5@acme-nord.example"}},
		4: {"job_title": "Magazzino", "soprannome": "Luca"},
		5: {"job_title": ""},
		8: {"emails": l{"sconto_50%@esempio.example"}},
		// 6 has no custom value at all.
		6: nil,
	}
	// The zero that some countries write in brackets, and that Italy dials.
	bracketed := map[int]string{9: "+44 (0)20 7946 0958", 10: "+49 (0)30 123456", 11: "+33 (0)1 23 45 67 89", 12: "+41 (0)44 668 18 00", 13: "+39 (0)2 87654321"}
	for i, name := range peopleNames {
		args := m{"name": name}
		switch {
		case i == 26 || i == 27:
			args["company_id"] = d.id("company", "cancellata")
		case i < 28:
			args["company_id"] = d.id("company", employers[i%len(employers)])
		}
		custom, special := extra[i]
		if !special {
			custom = m{"emails": l{fmt.Sprintf("persona%02d@esempio.example", i)}, "phone_number": l{fmt.Sprintf("+44 20 7946 01%02d", i)}, "job_title": []string{"Tecnico", "Acquisti", "Titolare"}[i%3]}
		}
		if number, ok := bracketed[i]; ok {
			custom["phone_number"] = l{number}
		}
		if custom != nil {
			args["custom_fields"] = custom
		}
		d.create("people", fmt.Sprint(i), args)
	}
}

func (d *dataset) makeDeals() {
	d.t.Helper()
	companies := []string{"agora", "damico", "nord", "rossi", "percento", "vuota"}
	amounts := l{0.1, 0.2, 0.3, 19.99, 1234.56, 1000, 0, 1000000.5, 33.33, 250, 4999.99, 15000, 72.4, 8.05, 640, 120000, 1.05}
	for i := len(amounts); i < 30; i++ {
		amounts = append(amounts, float64(100*i)+0.25)
	}
	for i := range 30 {
		args := m{"name": fmt.Sprintf("Trattativa %02d", i), "company_id": d.id("company", companies[i%len(companies)]), "contact_id": d.id("people", fmt.Sprint(i%20))}
		custom := m{"stage": stages[i%len(stages)], "amount": amounts[i], "close_date": d.day(3*i - 40), "probabilita": i * 3}
		switch i {
		case 7:
			delete(custom, "amount")
			delete(custom, "close_date")
		case 20:
			args["name"], args["company_id"] = "Àncora & D'Amico 50%", d.id("company", "cancellata")
			custom["costo"], custom["origine"] = 12.5, "Fiera"
		case 21:
			args["contact_id"] = d.id("people", "25")
			custom["costo"], custom["origine"] = 7, "Passaparola"
		case 22:
			custom["costo"] = 20
		case 24, 25:
			delete(custom, "stage")
		case 26:
			custom["stage"] = lostStage
		case 27:
			custom = nil
			delete(args, "company_id")
			delete(args, "contact_id")
		}
		if custom != nil {
			args["custom_fields"] = custom
		}
		d.create("opportunity", fmt.Sprint(i), args)
	}
}

func (d *dataset) makeTasks() {
	d.t.Helper()
	me, mate, far := d.user(anna), d.user(bruno), d.user(dario)
	for _, task := range []struct {
		key, title, due, status string
		assignees               l
		more                    m
		links                   m
	}{
		{"scaduta", "Chiamare Àgorà", d.moment(-10, "09:00"), "Da fare", l{me}, m{"priority": "Alta", "description": "Chiedere di **D'Amico**\n- [ ] prezzo\n- [x] sconto 50%"}, m{"company_ids": d.idsOf("company", "agora")}},
		{"scaduta-ieri", "Scaduta ieri sera", d.moment(-1, "23:30"), "In corso", l{me, mate}, nil, nil},
		{"scaduta-ieri-23", "Scaduta ieri alle 23 e un quarto", d.moment(-1, "23:15"), "Da fare", nil, nil, nil},
		// Before Rome's midnight in winter (23:00 UTC) and in summer (22:00).
		{"scaduta-ieri-21", "Scaduta ieri alle 21 e mezza", d.moment(-1, "21:30"), "Da fare", l{far}, nil, nil},
		{"scaduta-vecchia", "Scaduta da molto", d.moment(-45, "12:00"), "Da fare", nil, m{"priority": "Bassa"}, m{"people_ids": d.idsOf("people", "25", "0")}},
		{"scaduta-senza-stato", "Scaduta senza stato", d.moment(-2, "08:00"), "", l{mate}, nil, nil},
		{"fatta", "Fatta in ritardo", d.moment(-3, "10:00"), "Completata", l{me}, nil, m{"opportunity_ids": d.idsOf("opportunity", "0")}},
		{"oggi-inizio", "Oggi a mezzanotte", d.moment(0, "00:00"), "Da fare", l{me}, nil, nil},
		{"oggi", "Oggi a mezzogiorno", d.moment(0, "12:00"), "Da fare", l{mate}, m{"priority": "Media"}, nil},
		{"oggi-sera", "Oggi alle 23 e mezza", d.moment(0, "23:30"), "In corso", l{me}, nil, nil},
		{"oggi-fatta", "Oggi, già fatta", d.moment(0, "15:00"), "Completata", l{me}, nil, nil},
		{"tre-giorni", "Fra tre giorni", d.moment(3, "10:00"), "Da fare", l{me, mate, far}, nil, m{"company_ids": d.idsOf("company", "agora", "damico"), "people_ids": d.idsOf("people", "0"), "opportunity_ids": d.idsOf("opportunity", "1")}},
		{"sei-giorni", "Fra sei giorni, di sera", d.moment(6, "23:30"), "Da fare", l{me}, nil, nil},
		{"sette-giorni", "Fra sette giorni, a mezzanotte", d.moment(7, "00:00"), "Da fare", l{me}, nil, nil},
		// Still in the week of a person whose day is ahead of UTC's, no longer in that of the others.
		{"sette-giorni-alba", "Fra sette giorni, all'alba", d.moment(7, "05:00"), "Da fare", nil, nil, nil},
		{"sette-giorni-mattina", "Fra sette giorni, di mattina", d.moment(7, "06:00"), "Da fare", nil, nil, nil},
		{"sette-giorni-giorno", "Fra sette giorni, a mezzogiorno", d.moment(7, "12:00"), "Da fare", nil, nil, nil},
		// Between Rome's midnight and UTC's, in the week of Rome and not in Kiritimati's.
		{"sette-giorni-pomeriggio", "Fra sette giorni, di pomeriggio", d.moment(7, "15:00"), "Da fare", nil, nil, nil},
		{"otto-giorni", "Fra otto giorni", d.moment(8, "09:00"), "Da fare", l{mate}, nil, nil},
		{"lontana", "Fra due mesi", d.moment(60, "09:00"), "Da fare", l{d.user(carla)}, nil, nil},
		{"senza-data", "Senza scadenza", "", "Da fare", l{me}, nil, nil},
		{"nuda", "Senza niente", "", "", nil, nil, nil},
		{"percento", `Sconto 100%_ok\ 😀`, d.moment(20, "09:00"), "Da fare", nil, nil, nil},
		{"tutti", "Invito a tutti", d.moment(30, "09:00"), "Da fare", l{d.user(elena)}, nil, m{"people_ids": d.manyPeople()}},
		{"cancellata", "Attività cancellata", d.moment(-5, "09:00"), "Da fare", l{me}, nil, nil},
	} {
		args, custom := m{"title": task.title}, m{}
		maps.Copy(custom, task.more)
		if task.due != "" {
			custom["due_date"] = task.due
		}
		if task.status != "" {
			custom["status"] = task.status
		}
		if len(custom) > 0 {
			args["custom_fields"] = custom
		}
		if task.assignees != nil {
			args["assignee_ids"] = task.assignees
		}
		maps.Copy(args, task.links)
		d.create("task", task.key, args)
	}
}

// manyPeople are more than the 25 a record shows of one relation, the one deleted later included.
func (d *dataset) manyPeople() l {
	ids := make(l, 0, 28)
	for i := range 28 {
		ids = append(ids, d.id("people", fmt.Sprint(i)))
	}
	return ids
}

func (d *dataset) makeNotes() {
	d.t.Helper()
	for _, note := range []struct {
		key, title, body string
		links            m
	}{
		{"tre-tipi", "Riunione con Àgorà", "## Riunione\nParlato con **Ada** di `100%_ok\\`\n- uno\n- due\n\nCittà: Forlì", m{"company_ids": d.idsOf("company", "agora"), "people_ids": d.manyPeople(), "opportunity_ids": d.idsOf("opportunity", "0", "1")}},
		{"ostile", "HTML ostile", hostileHTML, m{"company_ids": d.idsOf("company", "html")}},
		{"senza-testo", "Nota senza testo", "", m{"company_ids": d.idsOf("company", "agora")}},
		{"sola", "Nota sola", "Non è legata a niente", nil},
		{"apostrofo", "Cita un cliente", "Parlato con D'Amico di quadri", nil},
		{"persona-cancellata", "Di una persona cancellata", "<p>Prezzo&nbsp;netto e sconto</p><p>alfa</p>", m{"people_ids": d.idsOf("people", "25")}},
		{"azienda-cancellata", "Di un'azienda cancellata", "<p>Riga uno<br>riga due</p>", m{"company_ids": d.idsOf("company", "cancellata", "nord")}},
		{"lunga", longName, strings.Repeat("Parola àè 😀 ", 40), m{"opportunity_ids": d.idsOf("opportunity", "2")}},
		{"tabella", "Tabella ed elenco", "| a | b |\n|---|---|\n| 1 | 2 |\n\n1. primo\n2. secondo\n\n> citazione\n\n[sito](https://esempio.example)", nil},
		{"cancellata", "Nota cancellata", "Testo da buttare", m{"company_ids": d.idsOf("company", "agora")}},
	} {
		args := m{"title": note.title}
		if note.body != "" {
			args["custom_fields"] = m{"body": note.body}
		}
		maps.Copy(args, note.links)
		d.create("note", note.key, args)
	}
	companies := []string{"agora", "damico", "nord"}
	for i := range 12 {
		d.create("note", fmt.Sprint(i), m{
			"title": fmt.Sprintf("Telefonata %02d", i), "custom_fields": m{"body": fmt.Sprintf("Richiamare fra %d giorni", i+1)},
			"company_ids": d.idsOf("company", companies[i%3]), "people_ids": d.idsOf("people", fmt.Sprint(i)),
		})
	}
}
