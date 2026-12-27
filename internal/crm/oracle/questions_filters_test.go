//go:build crm_oracle

package oracle

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// where asks a list with one filter; first keeps the records of a long answer to a few, its total
// saying how many there are.
func where(filter m) m        { return m{"filter": filter} }
func first(n int, filter m) m { return m{"filter": filter, "per_page": n} }

// custom is a condition on one custom field.
func custom(code string, condition m) m { return m{"custom_fields": m{code: condition}} }

func (q *questions) filters() {
	q.nativeFilters()
	q.textAndNumberFilters()
	q.dateFilters()
	q.choiceFilters()
	q.listValueFilters()
	q.literalCharacters()
	q.relationFilters()
	q.logicFilters()
	q.filterErrors()
	q.searches()
	q.spellings()
}

func (q *questions) nativeFilters() {
	q.ask("name-eq", companies, where(m{"name": m{"$eq": "Rossi Srl"}}))
	q.none("name-eq-in-other-case", companies, where(m{"name": m{"$eq": "ROSSI SRL"}}))
	q.ask("name-contains-in-other-case", companies, where(m{"name": m{"$contains": "ROSSI"}}))
	q.ask("name-contains-accents-in-other-case", companies, where(m{"name": m{"$contains": "ÀGORÀ"}}))
	q.none("name-contains-without-accents", companies, where(m{"name": m{"$contains": "agora"}}))
	q.ask("name-contains-percent", companies, where(m{"name": m{"$contains": "%"}}))
	q.ask("name-contains-underscore", companies, where(m{"name": m{"$contains": "_"}}))
	q.ask("name-contains-backslash", companies, where(m{"name": m{"$contains": `\`}}))
	q.ask("name-contains-apostrophe", people, where(m{"name": m{"$contains": "D'Am"}}))
	q.ask("name-contains-emoji", people, where(m{"name": m{"$contains": "😀"}}))
	q.ask("name-starts-with", people, where(m{"name": m{"$starts_with": "z"}}))
	q.ask("name-ends-with", people, where(m{"name": m{"$ends_with": "MÜLLER"}}))
	q.none("name-is-empty", companies, where(m{"name": m{"$is_empty": true}}))
	q.ask("title-contains", notes, where(m{"title": m{"$contains": "nota"}}))
	q.ask("source-eq", companies, where(m{"creation_source": m{"$eq": "api"}}))
	q.ask("source-in", people, where(m{"creation_source": m{"$in": l{"api", "web"}}}))
	q.ask("source-in-with-one-value-and-no-list", companies, where(m{"creation_source": m{"$in": "api"}}))
	q.ask("source-not-in", companies, where(m{"creation_source": m{"$not_in": l{"mcp"}}}))
}

func (q *questions) textAndNumberFilters() {
	q.ask("text-eq", people, where(custom("job_title", m{"$eq": "Direttrice"})))
	q.none("text-eq-in-other-case", people, where(custom("job_title", m{"$eq": "direttrice"})))
	q.ask("text-contains", companies, where(custom("settore", m{"$contains": "50%_"})))
	q.ask("text-starts-with", people, where(custom("job_title", m{"$starts_with": "città"})))
	q.ask("text-ends-with", people, where(custom("job_title", m{"$ends_with": `\`})))
	q.ask("text-is-empty", people, where(custom("job_title", m{"$is_empty": true})))
	q.ask("text-is-not-empty", companies, where(custom("settore", m{"$is_empty": false})))
	q.ask("number-eq", companies, where(custom("dipendenti", m{"$eq": 0})))
	q.ask("number-gt-and-lt", companies, where(custom("dipendenti", m{"$gt": 7, "$lt": 43})))
	q.ask("number-gte-and-lte", companies, where(custom("dipendenti", m{"$gte": 7, "$lte": 16})))
	q.ask("number-below-zero", companies, where(custom("dipendenti", m{"$lt": 0})))
	q.ask("number-as-text", companies, where(custom("dipendenti", m{"$eq": "15"})))
	q.ask("number-is-empty", companies, where(custom("dipendenti", m{"$is_empty": true})))
	q.ask("currency-eq", deals, where(custom("amount", m{"$eq": 0.2})))
	q.ask("currency-gte", deals, where(custom("amount", m{"$gte": 15000})))
	q.ask("currency-between", deals, where(custom("amount", m{"$gt": 0, "$lte": 19.99})))
	q.ask("currency-is-empty", deals, where(custom("amount", m{"$is_empty": true})))
	q.ask("toggle-eq", companies, where(custom("icp", m{"$eq": true})))
	q.ask("toggle-eq-false", companies, where(custom("icp", m{"$eq": false})))
	q.ask("toggle-is-empty", companies, first(4, custom("fornitore", m{"$is_empty": true})))
	q.ask("toggle-as-text", companies, where(custom("fornitore", m{"$eq": "true"})))
	q.ask("checkbox-eq", companies, where(custom("contratto_firmato", m{"$eq": true})))
	q.ask("checkbox-eq-false", companies, where(custom("contratto_firmato", m{"$eq": false})))
}

// dateFilters ask a day as a person in Rome and as one with no time zone, who is read as UTC.
func (q *questions) dateFilters() {
	d := q.d
	today, romeMidnight := d.day(0), d.day(-1)+"T23:00:00.000Z"
	for _, asker := range []person{bruno, elena} {
		name := map[string]string{bruno.Name: "in-rome", elena.Name: "in-utc"}[asker.Name]
		q.ask("due-today-"+name, tasks, where(custom("due_date", m{"$eq": today})), asker)
		q.ask("due-before-today-"+name, tasks, where(custom("due_date", m{"$lt": today})), asker)
		q.ask("due-up-to-yesterday-"+name, tasks, where(custom("due_date", m{"$lte": d.day(-1)})), asker)
		q.ask("due-after-in-six-days-"+name, tasks, where(custom("due_date", m{"$gt": d.day(6)})), asker)
		q.ask("due-from-in-seven-days-"+name, tasks, where(custom("due_date", m{"$gte": d.day(7)})), asker)
		q.ask("created-on-a-day-"+name, deals, where(m{"created_at": m{"$eq": d.day(-20)}}), asker)
	}
	q.none("due-at-a-moment-nobody-has", tasks, where(custom("due_date", m{"$eq": d.moment(0, "12:01")})))
	q.ask("due-at-a-moment", tasks, where(custom("due_date", m{"$eq": d.moment(0, "12:00")})))
	q.ask("due-from-a-moment-with-offset", tasks, where(custom("due_date", m{"$gte": d.day(8) + "T10:00:00+01:00"})))
	for _, asker := range []person{bruno, elena} {
		name := map[string]string{bruno.Name: "in-rome", elena.Name: "in-utc"}[asker.Name]
		q.ask("due-from-a-moment-without-offset-"+name, tasks, where(custom("due_date", m{"$gte": d.day(8) + "T10:00:00"})), asker)
	}
	q.ask("due-is-empty", tasks, where(custom("due_date", m{"$is_empty": true})))
	q.ask("date-eq", deals, where(custom("close_date", m{"$eq": d.day(-1)})))
	q.ask("date-between", deals, where(custom("close_date", m{"$gte": d.day(0), "$lt": d.day(14)})))
	q.ask("date-gt-and-lte", deals, where(custom("close_date", m{"$gt": d.day(20), "$lte": d.day(26)})))
	q.ask("date-is-empty", deals, where(custom("close_date", m{"$is_empty": true})))
	q.ask("date-from-a-moment", deals, where(custom("close_date", m{"$gte": d.day(35) + "T10:00:00Z"})))
	// The cockpit's (web/src/crm/crmFilters.ts): local midnight, as toISOString writes it.
	q.ask("updated-since-a-midnight", deals, where(m{"updated_at": m{"$gte": romeMidnight}}))
	q.ask("updated-before-a-midnight", deals, first(4, m{"updated_at": m{"$lt": d.day(-60) + "T23:00:00.000Z"}}))
	q.ask("created-after", companies, first(4, m{"created_at": m{"$gt": d.day(-30)}}))
	q.none("created-is-empty", companies, where(m{"created_at": m{"$is_empty": true}}))
	// The dates of deals 10 to 13 are setDates' own.
	q.ask("deals-stale-for-thirty-days", deals, where(m{"stale_days": m{"$gte": 30}, "name": m{"$contains": "Trattativa 1"}}))
	q.none("deals-stale-for-the-most-days", deals, where(m{"stale_days": m{"$gte": 3650}}))
}

func (q *questions) choiceFilters() {
	d := q.d
	id := func(entity, code, label string) string { return d.option(entity, code, label) }
	q.ask("stage-eq-in-other-case", deals, where(custom("stage", m{"$eq": "chiusa vinta"})))
	q.ask("stage-eq-by-id", deals, where(custom("stage", m{"$eq": id("opportunity", "stage", "Chiusa persa")})))
	// The cockpit's columns past the first page of the pipeline (web/src/crm/useStageDeals.ts).
	q.ask("stage-is-empty", deals, m{"page": 1, "per_page": 25, "include": l{"company", "contact"}, "filter": custom("stage", m{"$is_empty": true})})
	q.ask("stage-in-by-id", deals, where(custom("stage", m{"$in": l{id("opportunity", "stage", "Prospezione"), id("opportunity", "stage", "Qualificazione")}})))
	q.ask("stage-in-by-name", deals, where(custom("stage", m{"$in": l{"Chiusa vinta", "Chiusa persa"}})))
	q.ask("stage-not-in", deals, where(m{"name": m{"$contains": "Trattativa 2"}, "custom_fields": m{"stage": m{"$not_in": l{"Chiusa vinta", "Chiusa persa", "Prospezione", "Qualificazione"}}}}))
	q.refuse("stage-that-was-deleted", deals, where(custom("stage", m{"$eq": id("opportunity", "stage", lostStage)})))
	q.refuse("stage-nobody-has", deals, where(custom("stage", m{"$eq": "Vinta"})))
	q.ask("select-in", companies, where(custom("zona", m{"$in": l{id("company", "zona", "Nord"), id("company", "zona", "Sud")}})))
	q.ask("radio-eq", companies, where(custom("pagamento", m{"$eq": "Bonifico"})))
	q.ask("radio-not-in", companies, first(3, custom("pagamento", m{"$not_in": l{"Bonifico"}})))
	q.ask("buttons-in", companies, where(custom("dimensione", m{"$in": l{id("company", "dimensione", "Piccola")}})))
	q.ask("buttons-is-empty", companies, first(3, custom("dimensione", m{"$is_empty": true})))
	q.ask("multi-select-has-any", companies, where(custom("interessi", m{"$has_any": l{id("company", "interessi", "Cavi"), id("company", "interessi", "Luci")}})))
	q.ask("multi-select-has-any-by-name", companies, where(custom("interessi", m{"$has_any": l{"cavi"}})))
	q.ask("multi-select-has-none", companies, first(3, custom("interessi", m{"$has_none": l{"Cavi"}})))
	q.none("multi-select-has-any-of-an-old-choice", companies, where(custom("interessi", m{"$has_any": l{"Quadri"}})))
	q.ask("multi-select-is-not-empty", companies, where(custom("interessi", m{"$is_empty": false})))
	q.ask("checkbox-list-has-any", companies, where(custom("certificazioni", m{"$has_any": l{"ISO 14001"}})))
	q.ask("checkbox-list-has-none", companies, first(3, custom("certificazioni", m{"$has_none": l{"ISO 14001"}})))
	// The cockpit's "Le mie attività" (web/src/crm/myTasks.ts).
	q.ask("my-open-tasks", tasks, m{"sort": sorted("due_date", "asc"), "per_page": 25, "filter": m{"assigned_to_me": m{"$eq": true}, "custom_fields": m{"status": m{"$not_in": l{id("task", "status", "Completata")}}}}}, anna)
	q.ask("my-tasks-of-another", tasks, where(m{"assigned_to_me": m{"$eq": true}}), dario)
}

func (q *questions) listValueFilters() {
	q.ask("email-has-any-in-other-case", people, where(custom("emails", m{"$has_any": l{"ADA.esempio@agora.EXAMPLE", "bruna@damico.example"}})))
	q.ask("email-has-none", people, first(3, custom("emails", m{"$has_none": l{"bruna@damico.example"}})))
	q.ask("email-contains", people, where(custom("emails", m{"$contains": "ZOE3@"})))
	q.ask("email-starts-with", people, where(custom("emails", m{"$starts_with": "ada@"})))
	q.ask("email-ends-with", people, where(custom("emails", m{"$ends_with": "@damico.example"})))
	q.ask("email-is-empty", people, where(custom("emails", m{"$is_empty": true})))
	q.ask("email-domain-in", people, where(custom("emails", m{"domain": m{"$in": l{"Damico.example"}}})))
	q.ask("email-domain-not-in", people, first(25, custom("emails", m{"domain": m{"$not_in": l{"esempio.example"}}})))
	q.refuse("email-eq", people, where(custom("emails", m{"$eq": "bruna@damico.example"})))
	q.ask("phone-has-any", people, where(custom("phone_number", m{"$has_any": l{"+39 02 123456"}})))
	q.ask("phone-has-any-with-dashes", people, where(custom("phone_number", m{"$has_any": l{"+39 02-123.456"}})))
	q.ask("phone-has-any-with-extension", people, where(custom("phone_number", m{"$has_any": l{"+1 202 555 0101 ext 12"}})))
	q.none("phone-has-any-without-extension", people, where(custom("phone_number", m{"$has_any": l{"+1 202 555 0101"}})))
	q.refuse("phone-has-any-without-prefix", people, where(custom("phone_number", m{"$has_any": l{"02123456"}})))
	q.ask("phone-has-none", people, first(3, custom("phone_number", m{"$has_none": l{"+39 02 123456"}})))
	q.ask("phone-contains", people, where(custom("phone_number", m{"$contains": "123456"})))
	q.ask("phone-starts-with", people, first(3, custom("phone_number", m{"$starts_with": "+44"})))
	q.ask("phone-ends-with", people, where(custom("phone_number", m{"$ends_with": "ext=12"})))
	q.ask("phone-is-empty", people, where(custom("phone_number", m{"$is_empty": true})))
	// The cockpit's import (web/src/crm/import/companyLinks.ts).
	q.ask("domain-has-any", companies, where(custom("domains", m{"$has_any": l{"damico.example"}})))
	q.ask("domain-has-any-as-address", companies, where(custom("domains", m{"$has_any": l{"https://WWW.damico.example/contatti"}})))
	q.ask("domain-has-none", companies, first(3, custom("domains", m{"$has_none": l{"damico.example"}})))
	q.ask("domain-contains", companies, where(custom("domains", m{"$contains": "acme"})))
	q.ask("domain-starts-and-ends-with", companies, where(custom("domains", m{"$starts_with": "ros", "$ends_with": ".EXAMPLE"})))
	q.ask("domain-is-empty", companies, first(3, custom("domains", m{"$is_empty": true})))
	q.ask("link-has-any-without-scheme", companies, where(custom("sito", m{"$has_any": l{"www.damico.example"}})))
	q.ask("link-has-any-in-other-case", companies, where(custom("sito", m{"$has_any": l{"HTTPS://agora.example/prodotti"}})))
	q.ask("link-has-none", companies, first(3, custom("sito", m{"$has_none": l{"www.damico.example"}})))
	q.ask("link-starts-with-scheme", companies, where(custom("sito", m{"$starts_with": "https://"})))
	q.ask("link-domain-in", people, where(custom("linkedin", m{"domain": m{"$in": l{"linkedin.example"}}})))
	q.ask("tag-has-any", companies, where(custom("etichette", m{"$has_any": l{"Cliente"}})))
	q.ask("tag-has-any-in-other-case", companies, where(custom("etichette", m{"$has_any": l{"VIP"}})))
	q.ask("tag-has-none", companies, first(3, custom("etichette", m{"$has_none": l{"vip"}})))
	q.ask("tag-is-not-empty", companies, where(custom("etichette", m{"$is_empty": false})))
}

// literalCharacters asks the three partial operators for the characters LIKE gives a meaning to. A
// value holds a % and a _ among the emails and the links, none does among phones and domains.
func (q *questions) literalCharacters() {
	for _, field := range []struct {
		name, list, code string
		held             bool
	}{{"email", people, "emails", true}, {"link", companies, "sito", true}, {"phone", people, "phone_number", false}, {"domain", companies, "domains", false}} {
		for _, character := range []struct{ name, text string }{{"percent", "%"}, {"underscore", "_"}, {"backslash", `\`}} {
			for _, operator := range []string{"contains", "starts-with", "ends-with"} {
				want := none
				if field.held && operator == "contains" && character.name != "backslash" {
					want = some
				}
				test := m{"$" + strings.ReplaceAll(operator, "-", "_"): character.text}
				q.add(want, field.name+"-"+operator+"-"+character.name, field.list, where(custom(field.code, test)), nil)
			}
		}
	}
}

func (q *questions) relationFilters() {
	d := q.d
	in := func(ids ...any) m { return m{"$in": append(l{}, ids...)} }
	agora, lost := d.id("company", "agora"), d.id("company", "cancellata")
	q.ask("people-of-a-company", people, where(m{"company": in(agora)}))
	q.ask("people-not-of-a-company", people, first(3, m{"company": m{"$not_in": l{agora, d.id("company", "nord")}}}))
	q.ask("people-without-a-company", people, where(m{"company": m{"$is_empty": true}}))
	q.none("people-of-a-deleted-company", people, where(m{"company": in(lost)}))
	q.none("people-of-a-company-nobody-has", people, where(m{"company": in("01zzzzzzzzzzzzzzzzzzzzzzzz")}))
	q.ask("companies-of-an-owner", companies, where(m{"accountOwner": in(d.user(bruno))}))
	q.ask("companies-without-an-owner", companies, first(3, m{"accountOwner": m{"$is_empty": true}}))
	q.ask("companies-by-writer", companies, where(m{"creator": in(d.user(carla))}))
	q.ask("companies-not-by-writers", companies, where(m{"creator": m{"$not_in": l{d.user(carla), d.user(anna), d.user(bruno)}}}))
	q.ask("companies-of-a-person", companies, where(m{"people": in(d.id("people", "0"))}))
	q.ask("companies-of-a-deal", companies, where(m{"opportunities": in(d.id("opportunity", "1"))}))
	q.ask("deals-of-a-company", deals, where(m{"company": in(agora)}))
	q.ask("deals-of-a-contact", deals, where(m{"contact": in(d.id("people", "1"))}))
	q.ask("deals-without-a-contact", deals, where(m{"contact": m{"$is_empty": true}}))
	q.ask("notes-of-a-person", notes, where(m{"people": in(d.id("people", "3"))}))
	q.ask("notes-of-a-deal", notes, where(m{"opportunities": in(d.id("opportunity", "0"))}))
	q.none("notes-of-a-deleted-person", notes, where(m{"people": in(d.id("people", "25"))}))
	q.ask("notes-of-no-company", notes, where(m{"companies": m{"$is_empty": true}}))
	q.ask("notes-not-of-a-company", notes, first(25, m{"companies": m{"$not_in": l{agora, d.id("company", "damico"), d.id("company", "nord")}}}))
	q.ask("tasks-of-a-company", tasks, m{"sort": sorted("created_at", "desc"), "per_page": 25, "filter": m{"companies": in(agora)}})
	q.ask("tasks-of-a-person", tasks, where(m{"people": in(d.id("people", "0"))}))
	q.ask("tasks-of-a-deal", tasks, where(m{"opportunities": in(d.id("opportunity", "0"))}))
	q.ask("tasks-assigned-to", tasks, where(m{"assignees": in(d.user(dario), d.user(carla))}))
	q.ask("tasks-assigned-to-nobody", tasks, where(m{"assignees": m{"$is_empty": true}}))
	q.refuse("relation-to-an-id-of-another-shape", people, where(m{"company": in("Àgorà")}))
	q.refuse("relation-to-no-id", people, where(m{"company": in()}))
	q.refuse("relation-to-one-id-and-no-list", people, where(m{"company": m{"$eq": agora}}))
	q.none("relation-to-an-id-of-another-kind", people, where(m{"company": in(d.id("people", "0"))}))
	q.none("writer-by-an-id-nobody-has", companies, where(m{"creator": in("01zzzzzzzzzzzzzzzzzzzzzzzz")}))
	// Left out of the Go service. everyFilter asks one for each relation.
	q.ask("left-out-people-by-their-companys-field", people, where(m{"company": custom("zona", m{"$eq": "Sud"})}))
}

func (q *questions) logicFilters() {
	name := func(text string) m { return m{"name": m{"$contains": text}} }
	many := func(n int) l {
		conditions := make(l, 0, n)
		for i := range n {
			conditions = append(conditions, name(fmt.Sprintf("Trattativa %02d", i)))
		}
		return conditions
	}
	values := func(n int) l {
		emails := make(l, 0, n)
		for i := range n {
			emails = append(emails, fmt.Sprintf("persona%02d@esempio.example", i))
		}
		return emails
	}
	q.ask("and", companies, where(m{"$and": l{custom("icp", m{"$eq": true}), name("acme")}}))
	q.ask("or", companies, where(m{"$or": l{name("rossi"), custom("dipendenti", m{"$gt": 1000})}}))
	q.ask("not-includes-the-empty", companies, first(6, m{"$not": custom("icp", m{"$eq": true})}))
	q.ask("two-names-are-and", companies, where(m{"name": m{"$contains": "a"}, "custom_fields": m{"icp": m{"$eq": true}, "dipendenti": m{"$gte": 100}}}))
	q.ask("three-levels", deals, where(m{"$and": l{m{"$or": l{m{"$not": custom("amount", m{"$lt": 15000})}, name("01")}}, custom("stage", m{"$in": l{"Chiusa persa", "Qualificazione"}})}}))
	q.refuse("four-levels", deals, where(m{"$and": l{m{"$or": l{m{"$not": m{"$and": l{name("01")}}}}}}}))
	q.ask("twenty-conditions", deals, first(2, m{"$or": many(20)}))
	q.refuse("twenty-one-conditions", deals, where(m{"$or": many(21)}))
	q.ask("a-hundred-values", people, first(2, custom("emails", m{"$has_any": values(100)})))
	q.refuse("a-hundred-and-one-values", people, where(custom("emails", m{"$has_any": values(101)})))
	q.ask("empty-filter", companies, first(2, m{}))
	q.ask("empty-custom-fields", companies, first(2, m{"custom_fields": m{}}))
}

func (q *questions) filterErrors() {
	d := q.d
	filters := map[string]any{
		"error-unknown-field":               m{"fatturati": m{"$eq": 1}},
		"error-old-name-of-a-relation":      m{"company_id": m{"$eq": d.id("company", "agora")}},
		"error-custom-field-at-the-top":     m{"icp": m{"$eq": true}},
		"error-unknown-custom-field":        custom("fatturati", m{"$eq": 1}),
		"error-hidden-custom-field":         custom("vecchio_codice", m{"$eq": "C-0001"}),
		"error-long-text-field":             custom("indirizzo", m{"$contains": "Prova"}),
		"error-rich-text-field":             custom("profilo", m{"$contains": "quadri"}),
		"error-colour-field":                custom("colore", m{"$eq": "#0A80EA"}),
		"error-field-without-condition":     m{"name": m{}},
		"error-field-with-a-bare-value":     m{"name": "Acme"},
		"error-unknown-operator":            m{"name": m{"$like": "a"}},
		"error-operator-of-another-type":    m{"name": m{"$gt": "a"}},
		"error-has-any-on-text":             custom("settore", m{"$has_any": l{"a"}}),
		"error-eq-on-tags":                  custom("etichette", m{"$eq": "vip"}),
		"error-contains-on-a-number":        custom("dipendenti", m{"$contains": "4"}),
		"error-unknown-logic":               m{"$nor": l{m{"name": m{"$eq": "a"}}}},
		"error-and-of-nothing":              m{"$and": l{}},
		"error-or-of-one-object":            m{"$or": m{"name": m{"$eq": "a"}}},
		"error-not-of-a-list":               m{"$not": l{m{"name": m{"$eq": "a"}}}},
		"error-eq-null":                     m{"name": m{"$eq": nil}},
		"error-contains-nothing":            m{"name": m{"$contains": ""}},
		"error-contains-a-list":             m{"name": m{"$contains": l{"a"}}},
		"error-is-empty-with-a-word":        m{"name": m{"$is_empty": "forse"}},
		"error-unknown-source":              m{"creation_source": m{"$eq": "telefono"}},
		"error-date-in-words":               m{"created_at": m{"$gte": "ieri"}},
		"error-date-that-does-not-exist":    m{"created_at": m{"$gte": "2026-02-30"}},
		"error-date-the-italian-way":        custom("cliente_dal", m{"$gte": "03/11/2026"}),
		"error-number-in-words":             custom("dipendenti", m{"$gte": "dieci"}),
		"error-fraction-on-a-whole-number":  custom("dipendenti", m{"$gte": 1.5}),
		"error-toggle-in-words":             custom("icp", m{"$eq": "forse"}),
		"error-member-by-name":              m{"creator": m{"name": m{"$contains": "Anna"}}},
		"error-filter-as-a-list":            l{m{"name": m{"$eq": "a"}}},
		"error-filter-as-text":              "Acme",
		"error-stale-days-of-a-company":     m{"stale_days": m{"$gte": 30}},
		"error-assigned-to-me-on-a-company": m{"assigned_to_me": m{"$eq": true}},
	}
	for _, name := range slices.Sorted(maps.Keys(filters)) {
		q.refuse(name, companies, m{"filter": filters[name]})
	}
	q.refuse("error-stale-days-zero", deals, where(m{"stale_days": m{"$gte": 0}}))
	q.refuse("error-stale-days-past-the-limit", deals, where(m{"stale_days": m{"$gte": 3651}}))
	q.refuse("error-stale-days-at-most", deals, where(m{"stale_days": m{"$lte": 30}}))
	q.refuse("error-assigned-to-me-false", tasks, where(m{"assigned_to_me": m{"$eq": false}}))
	q.refuse("error-rich-text-of-a-note", notes, where(custom("body", m{"$contains": "Ada"})))
}

func (q *questions) searches() {
	search := func(text string) m { return m{"query": text} }
	q.ask("search-default-limit", "search", search("prova"))
	q.ask("search-limit-one", "search", m{"query": "a", "limit": 1})
	q.ask("search-limit-of-the-cockpit", "search", m{"query": "trattativa", "limit": 5})
	q.ask("search-limit-twenty", "search", m{"query": "trattativa", "limit": 20})
	q.refuse("search-limit-twenty-one", "search", m{"query": "a", "limit": 21})
	q.refuse("search-limit-zero", "search", m{"query": "a", "limit": 0})
	q.ask("search-percent", "search", search("%"))
	q.ask("search-underscore", "search", search("_"))
	q.ask("search-backslash", "search", search(`\`))
	q.ask("search-percent-underscore-backslash", "search", search(`100%_ok\`))
	q.ask("search-apostrophe", "search", search("D'Amico"))
	q.none("search-apostrophe-of-a-text", "search", search("Parlato con D'Amico"))
	q.ask("search-words-before-the-apostrophe-of-a-text", "search", search("Parlato con D"))
	q.ask("search-argument-nobody-declared", "search", m{"query": "prova", "entity": "people"})
	q.ask("search-accents-in-other-case", "search", search("SOCIETÀ ÀGORÀ"))
	q.none("search-without-accents", "search", search("societa"))
	q.ask("search-cyrillic-in-other-case", "search", search("ПРОВА"))
	q.ask("search-emoji", "search", search("😀"))
	q.none("search-255-emoji", "search", search(strings.Repeat("😀", 255)))
	q.refuse("search-256-emoji", "search", search(strings.Repeat("😀", 256)))
	q.ask("search-255-characters-of-a-name", "search", search(longName))
	q.refuse("search-nothing", "search", search(""))
	q.refuse("search-blanks", "search", search("   "))
	q.refuse("search-without-a-query", "search", nil)
	q.none("search-blanks-around", "search", search("  Vuota  "))
	q.none("search-words-in-another-order", "search", search("Nord Acme"))
	q.ask("search-an-email", "search", search("ADA.ESEMPIO@"))
	q.ask("search-a-domain", "search", search("damico.example"))
	q.ask("search-a-link", "search", search("linkedin.example/in"))
	q.ask("search-a-phone-with-prefix", "search", search("+39 02 123456"))
	q.ask("search-a-phone-without-prefix", "search", search("02123456"))
	q.ask("search-a-phone-with-dashes", "search", search("02-123456"))
	q.ask("search-a-phone-with-extension", "search", search("202-555-0101"))
	q.ask("search-a-colour", "search", search("#0a80ea"))
	q.ask("search-a-long-text", "search", search("20100 milano"))
	q.ask("search-the-text-of-a-note", "search", search("Forlì"))
	q.none("search-the-tags-of-a-note", "search", search("<strong>"))
	q.none("search-a-hidden-value", "search", search("C-0009"))
	q.none("search-a-number", "search", search("1200"))
	q.none("search-a-choice", "search", search("Bonifico"))
	q.none("search-a-tag", "search", search("vip"))
	q.none("search-a-deleted-record", "search", search("cancellata srl"))
	q.ask("search-a-company-by-its-people", "search", search("grassetto"))
}
