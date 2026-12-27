//go:build crm_oracle

package oracle

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

const schemaTool = "get-crm-schema-tool"

// kinds are the five entities, by the name the schema has for each and the tool that lists it.
var kinds = []struct{ entity, list string }{
	{"company", companies}, {"people", people}, {"opportunity", deals}, {"task", tasks}, {"note", notes},
}

// conditions stands, among the operators of a relation, for conditions on the related record's own
// fields.
const conditions = "conditions"

// leftOut is what the Go service refuses on purpose (the spec's section 4). It is still asked, once
// each, so that the refusal is a choice made against an answer on file.
var leftOut = []string{
	"company/people/" + conditions, "company/opportunities/" + conditions, "people/company/" + conditions,
	"opportunity/company/" + conditions, "opportunity/contact/" + conditions,
	"task/companies/" + conditions, "task/people/" + conditions, "task/opportunities/" + conditions,
	"note/companies/" + conditions, "note/people/" + conditions, "note/opportunities/" + conditions,
}

// neverEmpty are Relaticle's own fields that every record has.
var neverEmpty = []string{"name", "title", "created_at", "updated_at", "creation_source", "creator"}

// filterable is one name a list filters on: a field, a relation, or a sub-field as `emails.domain`.
type filterable struct {
	name, kind string
	custom     bool
	operators  []string
}

func words(list any) []string {
	texts := []string{}
	for _, item := range list.(l) {
		texts = append(texts, item.(string))
	}
	return texts
}

// filterables reads them from the answer of get-crm-schema-tool.
func filterables(schema any) []filterable {
	declared := at(schema, "structuredContent.filterable_fields").(m)
	names := []filterable{}
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		if name == "types" || name == "custom_fields" {
			continue
		}
		field := declared[name].(m)
		operators := words(field["operators"])
		if field["nested_example"] != nil {
			operators = append(operators, conditions)
		}
		names = append(names, filterable{name: name, kind: field["type"].(string), operators: operators})
	}
	fields, _ := declared["custom_fields"].(m)
	for _, code := range slices.Sorted(maps.Keys(fields)) {
		kind := at(fields[code], "type").(string)
		declaration := declared["types"].(m)[kind]
		names = append(names, filterable{name: code, kind: kind, custom: true, operators: words(at(declaration, "operators"))})
		subFields, _ := at(declaration, "sub_fields").(m)
		for _, sub := range slices.Sorted(maps.Keys(subFields)) {
			names = append(names, filterable{name: code + "." + sub, kind: sub, custom: true, operators: words(at(subFields[sub], "operators"))})
		}
	}
	return names
}

// everyFilter asks, once each and alone, the operators of every field and relation that no question
// before it has asked alone. Every operand is a value some records have and some do not.
func (q *questions) everyFilter() {
	asked := askedAlone(q.list)
	for _, kind := range kinds {
		live := int(one[int64](q.d.t, q.d.db, "SELECT count(*) FROM "+q.d.table(kind.entity)+" WHERE deleted_at IS NULL"))
		for _, field := range filterables(q.d.do(elena, schemaTool, m{"entity_type": kind.entity}, nil)) {
			for _, operator := range field.operators {
				pair := kind.entity + "/" + field.name + "/" + operator
				if asked[pair] {
					continue
				}
				prefix, want := "each-", some
				if slices.Contains(leftOut, pair) {
					prefix = "left-out-"
				}
				if operator == "$is_empty" && slices.Contains(neverEmpty, field.name) {
					want = none
				}
				asker := []person{}
				if field.kind == "date-time" && operator == "$eq" {
					asker = append(asker, elena) // A day is somebody's: this one is taken in UTC.
				}
				name := strings.NewReplacer("/", "-", "$", "", ".", "-").Replace(pair)
				q.add(want, prefix+name, kind.list, first(3, q.d.condition(kind.entity, field, operator)), asker)
				q.list[len(q.list)-1].fewerThan = live
			}
		}
	}
}

func (d *dataset) table(entity string) string {
	for _, kind := range entities {
		if kind.subject == entity {
			return kind.table
		}
	}
	d.t.Fatalf("no table for %s", entity)
	return ""
}

// condition is the filter of one operator on one field, with the dataset's own value for it.
func (d *dataset) condition(entity string, field filterable, operator string) m {
	d.t.Helper()
	value := d.operand(entity, field)
	text, _ := value.(string)
	half := len([]rune(text)) / 2
	var operand any
	switch operator {
	case "$is_empty":
		operand = true
	case "$in", "$not_in", "$has_any", "$has_none":
		operand = l{value}
	case "$contains":
		operand = string([]rune(text)[1:])
	case "$starts_with":
		operand = string([]rune(text)[:half])
	case "$ends_with":
		operand = string([]rune(text)[half:])
	case conditions:
		return m{field.name: relatedNamed(field.name)}
	default:
		operand = value
	}
	name, sub, inside := strings.Cut(field.name, ".")
	test := m{operator: operand}
	if inside {
		test = m{sub: test}
	}
	if field.custom {
		return custom(name, test)
	}
	return m{name: test}
}

// relatedNamed is a condition on the name of the records of a relation.
func relatedNamed(relation string) m {
	return m{"name": m{"$contains": map[string]string{
		"company": "Rossi", "companies": "Àgorà", "people": "Ada", "contact": "Müller", "opportunities": "Trattativa 01",
	}[relation]}}
}

// operand is a value that some records of the kind have in the field, and some do not. Of an ordered
// field it has others both below and above.
func (d *dataset) operand(entity string, field filterable) any {
	d.t.Helper()
	if field.name == "created_at" || field.name == "updated_at" {
		table := d.table(entity)
		return one[string](d.t, d.db, "SELECT to_char("+field.name+", 'YYYY-MM-DD') FROM "+table+
			" WHERE deleted_at IS NULL ORDER BY "+field.name+" OFFSET (SELECT count(*) / 2 FROM "+table+" WHERE deleted_at IS NULL) LIMIT 1")
	}
	value, ok := map[string]any{
		"company/name": "Acme Nord", "company/creation_source": "api", "company/creator": d.user(carla), "company/accountOwner": d.user(bruno),
		"company/people": d.id("people", "0"), "company/opportunities": d.id("opportunity", "1"),
		"company/icp": true, "company/domains": "rossi.example", "company/linkedin": "https://linkedin.example/company/Agora",
		"company/linkedin.domain": "linkedin.example", "company/settore": "Cartiere", "company/dipendenti": 15, "company/fatturato": 0.1,
		"company/cliente_dal": d.day(-30), "company/ultima_visita": d.day(-2), "company/fornitore": true, "company/contratto_firmato": true,
		"company/email_amministrazione": "amministrazione@damico.example", "company/email_amministrazione.domain": "damico.example",
		"company/centralino": "+442079460001", "company/sito": "https://www.damico.example", "company/sito.domain": "damico.example",
		"company/etichette": "vip", "company/zona": d.option("company", "zona", "Nord"), "company/pagamento": d.option("company", "pagamento", "Carta"),
		"company/dimensione": d.option("company", "dimensione", "Media"), "company/interessi": d.option("company", "interessi", "Cavi"),
		"company/certificazioni": d.option("company", "certificazioni", "ISO 14001"),

		"people/name": "Zoë Müller", "people/creation_source": "api", "people/creator": d.user(elena), "people/company": d.id("company", "agora"),
		"people/emails": "bruna@damico.example", "people/emails.domain": "damico.example", "people/phone_number": "+442079460018",
		"people/job_title": "Tecnico", "people/linkedin": "linkedin.example/in/carlo", "people/linkedin.domain": "linkedin.example",
		"people/compleanno": "1980-02-29",

		"opportunity/name": "Trattativa 05", "opportunity/creation_source": "api", "opportunity/creator": d.user(dario),
		"opportunity/company": d.id("company", "agora"), "opportunity/contact": d.id("people", "1"), "opportunity/stale_days": 30,
		"opportunity/amount": 19.99, "opportunity/costo": 12.5, "opportunity/probabilita": 39, "opportunity/close_date": d.day(-1),
		"opportunity/stage": d.option("opportunity", "stage", "Proposta di valore"),

		"task/title": "Oggi a mezzogiorno", "task/creation_source": "api", "task/creator": d.user(anna), "task/assignees": d.user(bruno),
		"task/companies": d.id("company", "agora"), "task/people": d.id("people", "0"), "task/opportunities": d.id("opportunity", "0"),
		"task/assigned_to_me": true, "task/status": d.option("task", "status", "In corso"), "task/priority": d.option("task", "priority", "Alta"),
		"task/due_date": d.day(3),

		"note/title": "Telefonata 05", "note/creation_source": "api", "note/creator": d.user(bruno),
		"note/companies": d.id("company", "damico"), "note/people": d.id("people", "3"), "note/opportunities": d.id("opportunity", "0"),
	}[entity+"/"+field.name]
	if !ok {
		d.t.Fatalf("the schema filters %s on %s, which has no operand here", entity, field.name)
	}
	return value
}

// askedAlone is every entity/field/operator that some question asked as its only condition and that
// found records. An empty list counts only where nothing else can come: `$is_empty` on a field that every
// record has.
func askedAlone(asked []question) map[string]bool {
	pairs := map[string]bool{}
	for _, q := range asked {
		i := slices.IndexFunc(kinds, func(kind struct{ entity, list string }) bool { return kind.list == q.call })
		filter, ok := q.args["filter"].(m)
		if i < 0 || !ok || q.want == refused {
			continue
		}
		found := pairsIn(filter)
		if len(found) != 1 {
			continue
		}
		field, operator, _ := strings.Cut(found[0], "/")
		if q.want == some || operator == "$is_empty" && slices.Contains(neverEmpty, field) {
			pairs[kinds[i].entity+"/"+found[0]] = true
		}
	}
	return pairs
}

// pairsIn reads the field/operator pairs of a filter. Those under $and, $or and $not are given back
// with that word before them, so that none counts as asked alone.
func pairsIn(filter m) []string {
	pairs := []string{}
	for name, test := range filter {
		tests, ok := test.(m)
		switch {
		case strings.HasPrefix(name, "$"):
			pairs = append(pairs, name)
		case name == "custom_fields":
			pairs = append(pairs, pairsIn(tests)...)
		case ok:
			for operator, operand := range tests {
				if strings.HasPrefix(operator, "$") {
					if operand != false { // `$is_empty: false` is the other question.
						pairs = append(pairs, name+"/"+operator)
					}
				} else if sub, inside := operand.(m); inside && operator == "domain" {
					for deeper := range sub {
						pairs = append(pairs, name+"."+operator+"/"+deeper)
					}
				} else {
					pairs = append(pairs, name+"/"+conditions)
				}
			}
		}
	}
	return pairs
}

// checkEveryFilterAsked holds the questions to what Relaticle says it filters on: each operator of each
// field and relation, asked alone or named in leftOut.
func checkEveryFilterAsked(t *testing.T, asked []question, schemas map[string]any) {
	t.Helper()
	pairs := askedAlone(asked)
	for _, kind := range kinds {
		if schemas[kind.entity] == nil {
			t.Errorf("the schema of %s was not asked", kind.entity)
			continue
		}
		for _, field := range filterables(schemas[kind.entity]) {
			for _, operator := range field.operators {
				if pair := kind.entity + "/" + field.name + "/" + operator; !pairs[pair] && !slices.Contains(leftOut, pair) {
					t.Errorf("no question asks %s alone", pair)
				}
			}
		}
	}
}
