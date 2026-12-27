//go:build crm_oracle

package oracle

import "strings"

const (
	companies = "list-companies-tool"
	people    = "list-people-tool"
	deals     = "list-opportunities-tool"
	tasks     = "list-tasks-tool"
	notes     = "list-notes-tool"
)

func sorted(field, direction string) m { return m{"field": field, "direction": direction} }

func (q *questions) records() {
	q.lists()
	q.sorts()
	q.listIncludes()
	q.oneRecord()
	q.recordErrors()
	for _, entity := range []string{"company", "people", "opportunity", "task", "note"} {
		q.ask("schema-"+entity, schemaTool, m{"entity_type": entity})
	}
	q.ask("schema-argument-nobody-declared", schemaTool, m{"entity_type": "note", "verbose": true})
	q.refuse("schema-of-nothing", schemaTool, nil)
	q.refuse("schema-of-unknown-kind", schemaTool, m{"entity_type": "deal"})
}

func (q *questions) lists() {
	q.ask("list-companies", companies, nil)
	q.ask("list-people", people, nil)
	q.ask("list-deals", deals, nil)
	q.ask("list-tasks", tasks, nil)
	q.ask("list-notes", notes, nil)
	q.ask("list-second-page", people, m{"page": 2, "per_page": 25})
	q.ask("list-second-page-of-the-default-size", tasks, m{"page": 2})
	q.none("list-page-past-the-end", deals, m{"page": 9})
	q.none("list-last-page-allowed", deals, m{"page": 1000000})
	q.refuse("list-page-past-the-limit", deals, m{"page": 1000001})
	q.refuse("list-page-zero", deals, m{"page": 0})
	q.ask("list-one-a-page", people, m{"per_page": 1})
	q.refuse("list-per-page-past-the-limit", people, m{"per_page": 26})
	q.refuse("list-per-page-zero", people, m{"per_page": 0})
	q.ask("list-per-page-as-text", notes, m{"per_page": "2"})
	q.refuse("list-per-page-as-a-word", notes, m{"per_page": "molti"})
	q.refuse("list-argument-nobody-declared", companies, m{"name": "Acme"})
}

func (q *questions) sorts() {
	d := q.d
	filled := func(code string) m { return m{"custom_fields": m{code: m{"$is_empty": false}}} }
	q.ask("sort-name", companies, m{"sort": sorted("name", "asc")})
	q.ask("sort-name-down", people, m{"sort": sorted("name", "desc"), "per_page": 5})
	q.ask("sort-without-direction", people, m{"sort": m{"field": "name"}, "per_page": 5})
	q.ask("sort-title", notes, m{"sort": sorted("title", "asc"), "per_page": 5})
	q.ask("sort-created", deals, m{"sort": sorted("created_at", "asc"), "per_page": 4})
	q.ask("sort-updated-down", deals, m{"sort": sorted("updated_at", "desc"), "per_page": 4})
	q.ask("sort-number", companies, m{"sort": sorted("dipendenti", "asc"), "filter": filled("dipendenti"), "per_page": 5})
	q.ask("sort-number-down", companies, m{"sort": sorted("dipendenti", "desc"), "per_page": 3})
	q.ask("sort-number-empty-last-page", companies, m{"sort": sorted("dipendenti", "asc"), "per_page": 3, "page": 4})
	q.ask("sort-number-down-empty-last-page", companies, m{"sort": sorted("dipendenti", "desc"), "per_page": 3, "page": 4})
	q.ask("sort-currency-down", deals, m{"sort": sorted("amount", "desc"), "per_page": 5})
	q.ask("sort-date", deals, m{"sort": sorted("close_date", "asc"), "per_page": 3})
	q.ask("sort-date-empty-end", deals, m{"sort": sorted("close_date", "asc"), "per_page": 3, "page": 10})
	q.ask("sort-date-time", tasks, m{"sort": sorted("due_date", "asc"), "per_page": 8})
	q.ask("sort-date-time-down", tasks, m{"sort": sorted("due_date", "desc"), "per_page": 4})
	q.ask("sort-text", companies, m{"sort": sorted("settore", "asc"), "filter": filled("settore")})
	q.ask("sort-choice", companies, m{"sort": sorted("zona", "asc"), "filter": filled("zona")})
	// Deals 13 and 14 are on the two stages setStages swaps, so the order of the options' ids, that of
	// the pipeline and that of the alphabet are three different answers.
	q.ask("sort-choice-that-was-moved", deals, m{"sort": sorted("stage", "desc"), "filter": m{"$or": l{m{"name": m{"$contains": "13"}}, m{"name": m{"$contains": "14"}}, m{"name": m{"$contains": "10"}}}}})
	q.ask("sort-toggle", companies, m{"sort": sorted("fornitore", "asc"), "filter": filled("fornitore")})
	q.refuse("sort-by-unknown-field", companies, m{"sort": sorted("fatturati", "asc")})
	q.refuse("sort-by-field-that-does-not-sort", companies, m{"sort": sorted("etichette", "asc")})
	q.refuse("sort-by-hidden-field", companies, m{"sort": sorted("vecchio_codice", "asc")})
	q.refuse("sort-by-unknown-field-of-a-task", tasks, m{"sort": sorted("description", "asc")})
	q.refuse("sort-by-unknown-field-of-a-note", notes, m{"sort": sorted("body", "asc")})
	q.refuse("sort-in-unknown-direction", people, m{"sort": sorted("name", "up")})
	q.refuse("sort-as-text", people, m{"sort": "-name"})
	q.refuse("sort-without-field", people, m{"sort": m{"direction": "asc"}})
	q.ask("sort-of-linked-notes", notes, m{"sort": sorted("created_at", "desc"), "per_page": 25, "filter": m{"companies": m{"$in": l{d.id("company", "agora")}}}, "include": l{"creator"}})
}

func (q *questions) listIncludes() {
	// The cockpit's own (web/src/crm/crmApi.ts, LIST_INCLUDE).
	q.ask("include-in-companies", companies, m{"include": l{"peopleCount", "opportunitiesCount"}, "per_page": 3})
	q.ask("include-in-people", people, m{"include": l{"company"}, "per_page": 3})
	q.ask("include-in-deals", deals, m{"include": l{"company", "contact"}, "per_page": 3})
	q.ask("include-in-notes", notes, m{"include": l{"creator"}, "per_page": 3})
	q.ask("include-owner-and-counts-in-companies", companies, m{"include": l{"creator", "accountOwner", "tasksCount", "notesCount"}, "per_page": 3})
	q.ask("include-counts-in-tasks", tasks, m{"include": l{"creator", "assigneesCount", "companiesCount", "peopleCount", "opportunitiesCount"}, "per_page": 3})
	q.ask("include-counts-in-notes", notes, m{"include": l{"companiesCount", "peopleCount", "opportunitiesCount"}, "per_page": 3})
	q.ask("include-counts-in-people", people, m{"include": l{"creator", "tasksCount", "notesCount"}, "per_page": 3})
	q.ask("include-counts-in-deals", deals, m{"include": l{"creator", "tasksCount", "notesCount"}, "per_page": 3})
	q.ask("include-whether-one-exists", companies, m{"include": l{"accountOwnerExists", "peopleExists"}, "per_page": 3})
	q.ask("include-nothing", companies, m{"include": l{}, "per_page": 1})
	q.refuse("include-many-in-a-list", companies, m{"include": l{"people"}})
	q.refuse("include-unknown-in-companies", companies, m{"include": l{"creator", "email"}})
	q.refuse("include-unknown-in-people", people, m{"include": l{"email"}})
	q.refuse("include-unknown-in-deals", deals, m{"include": l{"email"}})
	q.refuse("include-unknown-in-tasks", tasks, m{"include": l{"email"}})
	q.refuse("include-unknown-in-notes", notes, m{"include": l{"email"}})
	q.refuse("include-as-text", people, m{"include": "company"})
}

func (q *questions) oneRecord() {
	d := q.d
	get := func(name, entity, key string, include ...any) {
		args := m{"id": d.id(entity, key)}
		if len(include) > 0 {
			args["include"] = l(include)
		}
		q.ask(name, "get-"+entity+"-tool", args)
	}
	get("get-company", "company", "agora")
	// The cockpit's own (web/src/crm/CRMRecordPanel.tsx, RECORD_INCLUDE).
	get("get-company-with-relations", "company", "agora", "people", "opportunities", "creator", "accountOwner")
	get("get-company-with-everything", "company", "damico", "creator", "accountOwner", "people", "opportunities", "tasks", "notes", "peopleCount", "opportunitiesCount", "tasksCount", "notesCount")
	get("get-company-without-custom-values", "company", "vuota", "accountOwner", "people")
	get("get-company-with-only-a-hidden-value", "company", "nascosta")
	get("get-company-with-the-longest-name", "company", "lunga")
	get("get-company-made-over-rest", "company", "zeta", "creator", "people")
	get("get-person", "people", "0")
	get("get-person-with-relations", "people", "1", "company", "creator", "tasks", "notes", "tasksCount", "notesCount")
	get("get-person-with-a-hidden-value", "people", "4", "company")
	get("get-person-with-an-empty-text", "people", "5")
	get("get-person-without-custom-values", "people", "6")
	get("get-person-without-a-company", "people", "28", "company")
	get("get-person-of-a-deleted-company", "people", "26", "company")
	get("get-deal", "opportunity", "0")
	get("get-deal-with-relations", "opportunity", "0", "company", "contact", "creator", "tasks", "notes", "tasksCount", "notesCount")
	get("get-deal-of-a-deleted-company", "opportunity", "20", "company", "contact")
	get("get-deal-of-a-deleted-contact", "opportunity", "21", "company", "contact")
	get("get-deal-on-a-deleted-stage", "opportunity", "26")
	get("get-deal-with-nothing", "opportunity", "27", "company", "contact")
	get("get-task", "task", "scaduta")
	get("get-task-with-assignees", "task", "scaduta-ieri", "assignees")
	get("get-task-with-relations", "task", "tre-giorni", "creator", "assignees", "companies", "people", "opportunities", "assigneesCount", "companiesCount", "peopleCount", "opportunitiesCount")
	get("get-task-of-a-deleted-person", "task", "scaduta-vecchia", "people", "peopleCount")
	get("get-task-with-nothing", "task", "nuda", "assignees", "companies")
	get("get-note", "note", "tabella")
	get("get-note-linked-to-three-kinds", "note", "tre-tipi", "people", "companies", "opportunities", "creator", "peopleCount")
	get("get-note-of-a-deleted-company", "note", "azienda-cancellata", "people", "companies", "opportunities")
	get("get-note-with-hostile-html", "note", "ostile")
	get("get-note-without-text", "note", "senza-testo")
	get("get-note-with-a-long-text", "note", "lunga")
}

func (q *questions) recordErrors() {
	d := q.d
	const nobody = "01zzzzzzzzzzzzzzzzzzzzzzzz"
	for _, kind := range []struct{ entity, deleted, other string }{
		{"company", "cancellata", d.id("people", "0")},
		{"people", "25", d.id("company", "agora")},
		{"opportunity", "19", d.id("task", "oggi")},
		{"task", "cancellata", d.id("note", "sola")},
		{"note", "cancellata", d.id("opportunity", "0")},
	} {
		tool := "get-" + kind.entity + "-tool"
		q.refuse("get-deleted-"+kind.entity, tool, m{"id": d.id(kind.entity, kind.deleted)})
		q.refuse("get-"+kind.entity+"-by-the-id-of-another-kind", tool, m{"id": kind.other})
	}
	q.refuse("get-id-nobody-has", "get-company-tool", m{"id": nobody})
	q.refuse("get-id-of-another-shape", "get-people-tool", m{"id": "42"})
	for _, kind := range kinds {
		q.refuse("get-"+kind.entity+"-without-id", "get-"+kind.entity+"-tool", nil)
	}
	q.refuse("get-id-as-a-number", "get-note-tool", m{"id": 42})
	q.refuse("get-id-in-capitals", "get-company-tool", m{"id": strings.ToUpper(d.id("company", "agora"))})
	// What a list refuses, the record of one ignores.
	q.ask("get-argument-nobody-declared", "get-company-tool", m{"id": d.id("company", "nord"), "fields": l{"name"}})
	q.ask("get-with-unknown-include", "get-company-tool", m{"id": d.id("company", "nord"), "include": l{"creator", "email"}})
}
