package crm

// What a call asks to be saved, read from its JSON before the database is asked anything.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	customFieldsArgument = "custom_fields"
	// nameLimit is how many characters a name, a title or a tag holds.
	nameLimit = 255
)

// Write is what is to be saved in one record.
type Write struct {
	// Name is the record's name or title; nil leaves it as it is.
	Name *string
	// Refs are the columns that point at another row; a nil one is to point at none.
	Refs map[string]*string
	// Links are the rows a task or a note is linked to, by argument.
	Links map[string][]string
	// Custom are the custom fields by code, as they were sent. It is nil when the call has no
	// custom_fields at all, which for a new record is not the same as empty ones.
	Custom map[string]json.RawMessage

	// fields and formatted are read and converted by prepare, before the transaction.
	fields    []field
	formatted map[string]formatted

	// matched is the value an upsert finds its record by, which the record then always holds, and unkept why
	// that value can be looked for and not be kept. merges adds to the lists instead of replacing them. They
	// mean nothing for any other write.
	matched claim
	unkept  error
	merges  bool

	// wrong is what could not be read. It is said with whatever else is found wrong once the fields
	// are known, so that a person corrects everything at once.
	wrong refusals
}

// Origin is where a save comes from, as the history tells it.
type Origin struct {
	// Source is mcp or api.
	Source string
	// RunID and ActorRole name the agent's run behind the save; both empty for a person's own.
	RunID, ActorRole string
}

// target is an argument of a write that names other rows by their ids.
type target struct {
	argument string
	// label is how a person reads it.
	label string
	// table is where the rows are; users are the workspace's people.
	table string
}

var refTargets = map[string]target{
	"account_owner_id": {"account_owner_id", "Responsabile", usersTable}, //nolint:misspell // Italian.
	"company_id":       {"company_id", "Azienda", "companies"},
	"contact_id":       {"contact_id", "Contatto", "people"},
}

// told is how a history line reads the column, where it is not the argument's own label.
func (t target) told() string {
	if t.argument == "contact_id" {
		return "Referente"
	}
	return t.label
}

// recordLinks are the records a task or a note is linked to, in the order the history tells them.
var recordLinks = []target{
	{"company_ids", "Aziende", "companies"},
	{"people_ids", "Persone", "people"},
	{"opportunity_ids", "Opportunità", "opportunities"},
}

var assigneeLinks = target{"assignee_ids", "Assegnatari", usersTable}

// Accepted are the arguments a write of e takes.
func (e Entity) Accepted() []string {
	accepted := append([]string{e.name}, e.refs...)
	for _, link := range e.links {
		accepted = append(accepted, link.argument)
	}
	return append(accepted, customFieldsArgument)
}

// nameLabel is how a person reads the record's name.
func (e Entity) nameLabel() string {
	if e.name == "title" {
		return "Titolo"
	}
	return "Nome"
}

// ParseWrite reads the arguments of a write. An argument that does not exist is an error; a value of the
// wrong shape is kept in the Write and refused with the rest when it is saved.
func ParseWrite(e Entity, raw map[string]json.RawMessage) (Write, error) {
	accepted := e.Accepted()
	for _, name := range slices.Sorted(maps.Keys(raw)) {
		if !slices.Contains(accepted, name) {
			return Write{}, &InputError{fmt.Sprintf("%s non è accettato qui. Accettati: %s.", short(name), strings.Join(accepted, ", "))}
		}
	}
	w := Write{Refs: map[string]*string{}, Links: map[string][]string{}}
	if sent, there := raw[e.name]; there {
		w.readName(e, sent)
	}
	for _, column := range e.refs {
		if sent, there := raw[column]; there {
			w.readRef(refTargets[column], sent)
		}
	}
	for _, link := range e.links {
		if sent, there := raw[link.argument]; there {
			w.readLinks(link, sent)
		}
	}
	if sent, there := raw[customFieldsArgument]; there {
		w.readCustom(sent)
	}
	return w, nil
}

// withName is the write, refused when it has no name at all as whatever may make a record is.
func (w Write) withName(e Entity) Write {
	if w.Name == nil {
		w.wrong = w.wrong.clone()
		w.wrong.add(e.name, e.nameLabel(), "è obbligatorio.")
	}
	return w
}

func (w *Write) readName(e Entity, raw json.RawMessage) {
	sent, isText := opened(raw).(string)
	name := strings.TrimSpace(sent)
	w.Name = &name
	switch {
	case !isText && opened(raw) != nil:
		w.wrong.add(e.name, e.nameLabel(), "deve essere un testo.")
	case name == "":
		w.wrong.add(e.name, e.nameLabel(), "è obbligatorio.")
	case utf8.RuneCountInString(name) > nameLimit:
		w.wrong.add(e.name, e.nameLabel(), "non può superare %d caratteri.", nameLimit)
	case !storable(name):
		w.wrong.add(e.name, e.nameLabel(), "%s.", errNotStorable)
	}
}

func (w *Write) readRef(to target, raw json.RawMessage) {
	switch sent := opened(raw).(type) {
	case nil:
		w.Refs[to.argument] = nil
	case string:
		w.Refs[to.argument] = orNull(sent)
	default:
		w.wrong.add(to.argument, to.label, "serve un solo id, scritto come testo.")
	}
}

func (w *Write) readLinks(to target, raw json.RawMessage) {
	entries, isList := entriesOf(opened(raw))
	if !isList {
		w.wrong.add(to.argument, to.label, "serve un elenco di id; [] per nessuno.")
		return
	}
	if len(entries) > mostEntries {
		w.wrong.add(to.argument, to.label, "%s.", errTooMany)
		return
	}
	ids := []string{}
	for _, entry := range entries {
		id, isText := entry.(string)
		if !isText || id == "" {
			w.wrong.add(to.argument, to.label, "serve un elenco di id; [] per nessuno.")
			return
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	w.Links[to.argument] = ids
}

func (w *Write) readCustom(raw json.RawMessage) {
	w.Custom = map[string]json.RawMessage{}
	// PHP writes an object with nothing in it as [].
	if entries, isList := opened(raw).([]any); isList && len(entries) == 0 {
		return
	}
	if err := json.Unmarshal(raw, &w.Custom); err != nil || w.Custom == nil {
		w.Custom = map[string]json.RawMessage{}
		w.wrong.add(customFieldsArgument, customFieldsArgument, "deve essere un oggetto, il codice di ogni campo con il suo valore.")
	}
}

// opened is a value as JSON gives it, a number as it was written. What is no JSON is nothing: the call
// that brought it was already read once.
func opened(raw json.RawMessage) any {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil
	}
	return value
}

// entriesOf reads a list. An object in its place is the list of its values, as in Relaticle, in the
// order of their names.
func entriesOf(sent any) ([]any, bool) {
	switch sent := sent.(type) {
	case []any:
		return sent, true
	case map[string]any:
		entries := make([]any, 0, len(sent))
		for _, name := range slices.Sorted(maps.Keys(sent)) {
			entries = append(entries, sent[name])
		}
		return entries, true
	}
	return nil, false
}

// refusals are the wrong fields of a write in the order they were found, each said once.
type refusals struct{ fields, said []string }

// add refuses a field, by the label a person knows it by. The first thing wrong with it is enough.
func (r *refusals) add(field, label, format string, values ...any) {
	if slices.Contains(r.fields, field) {
		return
	}
	r.fields = append(r.fields, field)
	r.said = append(r.said, label+": "+fmt.Sprintf(format, values...))
}

func (r *refusals) clone() refusals {
	return refusals{fields: slices.Clone(r.fields), said: slices.Clone(r.said)}
}

// err is the one refusal of all of them, nil when there are none.
func (r *refusals) err() error {
	if len(r.said) == 0 {
		return nil
	}
	return &InputError{strings.Join(r.said, " ")}
}
