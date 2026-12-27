//go:build crm_oracle

package oracle

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type (
	m = map[string]any
	l = []any
)

// The five who write and ask. Relaticle takes a person's role from each call and their time zone from
// the database, where nothing of Aura's writes one: carla and elena have none, as everyone in use.
var (
	anna  = person{"a1000000-0000-4000-8000-000000000001", "Anna Prova", "anna@aura-misura.test", "admin", "Europe/Rome"}
	bruno = person{"b2000000-0000-4000-8000-000000000002", "Bruno Prova", "bruno@aura-misura.test", "member", "Europe/Rome"}
	carla = person{"c3000000-0000-4000-8000-000000000003", "Carla Prova", "carla@aura-misura.test", "member", ""}
	// dario is fourteen hours ahead of UTC: his day is another one for most of the day.
	dario  = person{"d4000000-0000-4000-8000-000000000004", "Dario D'Oltremare", "dario@aura-misura.test", "admin", "Pacific/Kiritimati"}
	elena  = person{"e5000000-0000-4000-8000-000000000005", "Elena Prova", "elena@aura-misura.test", "member", ""}
	askers = []person{anna, bruno, carla, dario, elena}
)

// agent and worker are what Aura sends beside a write of the agent's (internal/agent/mcptools/
// bridge_actor.go). A person's own click in the cockpit sends neither.
var (
	agent  = map[string]string{"X-Aura-Actor-Run-Id": "turn-0a11ce00-0000-4000-8000-000000000001", "X-Aura-Actor-Role": "parent"}
	worker = map[string]string{"X-Aura-Actor-Run-Id": "turn-0a11ce00-0000-4000-8000-000000000002", "X-Aura-Actor-Role": "worker"}
)

// dataset is the synthetic CRM. Its ids are Relaticle's, new at each recording, so everything is
// found by the name it has in this package.
type dataset struct {
	t  *testing.T
	c  *client
	db *pgx.Conn
	// today is midnight UTC of the day of the recording.
	today   time.Time
	ids     map[string]string
	users   map[string]string
	fields  map[string]string
	options map[string]string
	writes  int
}

func fillDataset(t *testing.T, c *client, db *pgx.Conn) *dataset {
	t.Helper()
	d := &dataset{
		t: t, c: c, db: db, today: time.Now().UTC().Truncate(24 * time.Hour),
		ids: map[string]string{}, users: map[string]string{}, fields: map[string]string{}, options: map[string]string{},
	}
	for _, p := range askers {
		me := d.do(p, "who-ami-tool", m{}, nil)
		d.users[p.Name] = at(me, "structuredContent.user.id").(string)
	}
	d.makeFields()
	d.setStages()
	d.makeRecords()
	d.edit()
	d.remove()
	d.hideFields()
	d.setDates()
	d.finishByHand()
	return d
}

// do is one write or read of the dataset, which has to succeed.
func (d *dataset) do(p person, tool string, args m, headers map[string]string) m {
	d.t.Helper()
	answered := d.c.tool(d.t, p, tool, args, headers)
	if answered.IsError {
		d.t.Fatalf("%s %v: %v", tool, args, answered.Answer)
	}
	return answered.Answer
}

func (d *dataset) rest(p person, method, route string, body any, want int) any {
	d.t.Helper()
	answered := d.c.rest(d.t, p, method, route, body)
	if status := answered.Answer["status"]; status != want {
		d.t.Fatalf("%s %s: %v, want %d: %v", method, route, status, want, answered.Answer["body"])
	}
	return answered.Answer["body"]
}

// create writes one record as the next of the five, and keeps its id under entity/key.
func (d *dataset) create(entity, key string, args m) {
	d.t.Helper()
	writer := askers[d.writes%len(askers)]
	headers := []map[string]string{nil, agent, nil}[d.writes%3]
	d.writes++
	d.keep(entity, key, at(d.do(writer, "create-"+entity+"-tool", args, headers), "structuredContent.data.id"))
}

func (d *dataset) keep(entity, key string, id any) {
	d.t.Helper()
	text, ok := id.(string)
	if _, taken := d.ids[entity+"/"+key]; !ok || text == "" || taken {
		d.t.Fatalf("no new id for %s/%s: %v", entity, key, id)
	}
	d.ids[entity+"/"+key] = text
}

func (d *dataset) id(entity, key string) string { return found(d.t, d.ids, entity+"/"+key) }
func (d *dataset) user(p person) string         { return found(d.t, d.users, p.Name) }

// field and option take a field by its code; an option by its label too.
func (d *dataset) field(entity, code string) string { return found(d.t, d.fields, entity+"/"+code) }
func (d *dataset) option(entity, code, label string) string {
	return found(d.t, d.options, entity+"/"+code+"/"+label)
}

func (d *dataset) idsOf(entity string, keys ...string) l {
	ids := make(l, 0, len(keys))
	for _, key := range keys {
		ids = append(ids, d.id(entity, key))
	}
	return ids
}

func found(t *testing.T, names map[string]string, name string) string {
	t.Helper()
	id, ok := names[name]
	if !ok {
		t.Fatalf("the dataset has no %s", name)
	}
	return id
}

// day is a date some days from today, moment a time of it, both UTC.
func (d *dataset) day(days int) string { return d.today.AddDate(0, 0, days).Format(time.DateOnly) }
func (d *dataset) moment(days int, clock string) string {
	return d.day(days) + "T" + clock + ":00Z"
}

type newField struct {
	entity, kind, name, code string
	options                  l
}

// newFields are one field of each type an administrator can add from Aura, on companies, and a few on
// the other two entities that take any. The type `record` is not among them: it wants a lookup_type,
// which Aura's route does not pass on. A `domain` field exists only as Relaticle's own.
var newFields = []newField{
	{"company", "text", "Settore", "settore", nil},
	{"company", "textarea", "Indirizzo", "indirizzo", nil},
	{"company", "rich-editor", "Profilo", "profilo", nil},
	{"company", "number", "Dipendenti", "dipendenti", nil},
	{"company", "currency", "Fatturato", "fatturato", nil},
	{"company", "date", "Cliente dal", "cliente_dal", nil},
	{"company", "date-time", "Ultima visita", "ultima_visita", nil},
	{"company", "toggle", "Fornitore", "fornitore", nil},
	{"company", "checkbox", "Contratto firmato", "contratto_firmato", nil},
	{"company", "color-picker", "Colore", "colore", nil},
	{"company", "email", "Email amministrazione", "email_amministrazione", nil},
	{"company", "phone", "Centralino", "centralino", nil},
	{"company", "link", "Sito", "sito", nil},
	{"company", "tags-input", "Etichette", "etichette", nil},
	{"company", "select", "Zona", "zona", l{"Nord", "Centro", "Sud"}},
	{"company", "radio", "Pagamento", "pagamento", l{"Bonifico", "Carta"}},
	{"company", "toggle-buttons", "Dimensione", "dimensione", l{"Piccola", "Media", "Grande"}},
	{"company", "multi-select", "Interessi", "interessi", l{"Quadri", "Cavi", "Luci"}},
	{"company", "checkbox-list", "Certificazioni", "certificazioni", l{"ISO 9001", "ISO 14001"}},
	{"company", "text", "Vecchio codice", "vecchio_codice", nil},
	{"people", "date", "Compleanno", "compleanno", nil},
	{"people", "text", "Soprannome", "soprannome", nil},
	{"opportunity", "number", "Probabilità", "probabilita", nil},
	{"opportunity", "currency", "Costo", "costo", nil},
	{"opportunity", "select", "Origine", "origine", l{"Fiera", "Passaparola"}},
}

func (d *dataset) makeFields() {
	d.t.Helper()
	for _, field := range newFields {
		body := m{"name": field.name, "type": field.kind}
		if field.options != nil {
			body["options"] = field.options
		}
		made := d.rest(anna, http.MethodPost, "aura/fields/"+field.entity, body, http.StatusCreated)
		if code := at(made, "data.code"); code != field.code {
			d.t.Fatalf("the field %s has the code %v, want %s", field.name, code, field.code)
		}
	}
	d.rest(anna, http.MethodPatch, "aura/fields/opportunity/"+d.readFields("opportunity")["costo"], m{"currency": "USD"}, http.StatusOK)
	for _, entity := range []string{"company", "people", "opportunity"} {
		for code, id := range d.readFields(entity) {
			d.fields[entity+"/"+code] = id
		}
	}
	for _, entity := range []string{"company", "opportunity", "task"} {
		d.readOptions(entity)
	}
}

func (d *dataset) readFields(entity string) map[string]string {
	d.t.Helper()
	fields := map[string]string{}
	for _, field := range at(d.rest(anna, http.MethodGet, "aura/fields/"+entity, nil, http.StatusOK), "data.fields").(l) {
		fields[at(field, "code").(string)] = at(field, "id").(string)
	}
	return fields
}

func (d *dataset) readOptions(entity string) {
	d.t.Helper()
	schema := d.do(anna, "get-crm-schema-tool", m{"entity_type": entity}, nil)
	for code, field := range at(schema, "structuredContent.custom_fields").(m) {
		options, _ := at(field, "options").(l)
		for _, option := range options {
			d.options[entity+"/"+code+"/"+at(option, "label").(string)] = at(option, "id").(string)
		}
	}
}

// lostStage is the stage finishByHand deletes under the deal that is on it.
const lostStage = "Da eliminare"

// setStages moves a stage out of the order it was made in, describes one, colours another and adds one.
func (d *dataset) setStages() {
	d.t.Helper()
	read := at(d.rest(anna, http.MethodGet, "aura/stages", nil, http.StatusOK), "data.options").(l)
	stages := make(l, 0, len(read)+1)
	for _, stage := range read {
		stages = append(stages, m{"id": at(stage, "id"), "was": at(stage, "name"), "name": at(stage, "name")})
	}
	stages[1].(m)["description"] = "Ha un bisogno e un budget"
	stages[2].(m)["color"] = "#db4beb"
	stages[3], stages[4] = stages[4], stages[3]
	stages = slices.Insert(stages, 5, any(m{"name": lostStage}))
	d.rest(anna, http.MethodPut, "aura/stages", m{"options": stages, "removed": l{}}, http.StatusOK)
	d.readOptions("opportunity")
}

// hideFields comes after the records, so each hidden field holds values, and renames one whose old
// name is already in the history.
func (d *dataset) hideFields() {
	d.t.Helper()
	for _, field := range []string{"company/vecchio_codice", "people/soprannome", "opportunity/origine"} {
		entity, code, _ := strings.Cut(field, "/")
		d.rest(anna, http.MethodPatch, "aura/fields/"+entity+"/"+d.field(entity, code), m{"active": false}, http.StatusOK)
	}
	d.rest(anna, http.MethodPatch, "aura/fields/company/"+d.field("company", "settore"), m{"name": "Settore merceologico"}, http.StatusOK)
}
