package crm

import (
	"slices"
	"strings"
)

// Entity is one of the five kinds of record.
type Entity struct {
	// Type is how custom fields, links and the history name it; Table is also the answers' `type`.
	Type, Table string
	// Title is how a person reads it.
	Title string
	// List, Get and Create are the names of its tools.
	List, Get, Create string

	// name is the column a person knows a record by.
	name string
	// match is the code of the custom field an import finds a record by; empty where there is none.
	match string
	// refs are the columns that point at another row, answered among the attributes.
	refs []string
	// links are the rows a write links it to, in the order the history tells them.
	links []target
	// relations are what a record can be asked with, in the order a refusal names them.
	relations []relation
}

// relation leads from a record, `r` in SQL, to other rows, `t`.
type relation struct {
	include string
	// table is what `t` is: a table of records, or users.
	table string
	// match is the condition between `t` and `r`, made of fixed names only.
	match string
	// column of `r` holds the id of the one row the relation leads to; empty when it leads to a list,
	// which only a single record may be asked with.
	column string
}

func (r relation) many() bool { return r.column == "" }

// ofActivity tells the tasks and the notes about a record: a list counts them, only a single record
// reads them, and no filter asks them.
func (r relation) ofActivity() bool { return r.include == "tasks" || r.include == "notes" }

const usersTable = "users"

var creatorRelation = toOne("creator", usersTable, "creator_id")

// toOne follows a column of the record.
func toOne(include, table, column string) relation {
	return relation{include: include, table: table, match: "t.id = r." + column, column: column}
}

// children are the rows whose column points at the record.
func children(include, table, column string) relation {
	return relation{include: include, table: table, match: "t." + column + " = r.id"}
}

// aboutRecord are the tasks or the notes linked to the record; link is `task` or `note`.
func aboutRecord(include, link, morph string) relation {
	return relation{include: include, table: include, match: linked(link, "t", "r", morph)}
}

// linkedRecords are the records a task or a note is linked to.
func linkedRecords(include, link, morph string) relation {
	return relation{include: include, table: include, match: linked(link, "r", "t", morph)}
}

// linked says that the task or note of one alias is linked to the record of the other.
func linked(link, activity, record, morph string) string {
	return "EXISTS (SELECT 1 FROM " + link + "ables l WHERE l." + link + "_id = " + activity + ".id AND l." +
		link + "able_type = '" + morph + "' AND l." + link + "able_id = " + record + ".id)"
}

// withActivity are the relations of a record followed by the tasks and notes about it.
func withActivity(morph string, relations ...relation) []relation {
	return append(relations, aboutRecord("tasks", "task", morph), aboutRecord("notes", "note", morph))
}

var entities = []Entity{
	{
		Type: "company", Table: "companies", Title: "Azienda", List: "list-companies-tool", Get: "get-company-tool", Create: "create-company-tool",
		name: "name", match: "domains", refs: []string{"account_owner_id"},
		relations: withActivity("company", creatorRelation,
			toOne("accountOwner", usersTable, "account_owner_id"),
			children("people", "people", "company_id"),
			children("opportunities", "opportunities", "company_id")),
	},
	{
		Type: "people", Table: "people", Title: "Persona", List: "list-people-tool", Get: "get-people-tool", Create: "create-people-tool",
		name: "name", match: "emails", refs: []string{"company_id"},
		relations: withActivity("people", creatorRelation, toOne("company", "companies", "company_id")),
	},
	{
		Type: "opportunity", Table: "opportunities", Title: "Opportunità", List: "list-opportunities-tool", Get: "get-opportunity-tool", Create: "create-opportunity-tool",
		name: "name", refs: []string{"company_id", "contact_id"},
		relations: withActivity("opportunity", creatorRelation,
			toOne("company", "companies", "company_id"),
			toOne("contact", "people", "contact_id")),
	},
	{
		Type: "task", Table: "tasks", Title: "Attività", List: "list-tasks-tool", Get: "get-task-tool", Create: "create-task-tool",
		name: "title", links: append(slices.Clone(recordLinks), assigneeLinks),
		relations: []relation{
			creatorRelation,
			{include: "assignees", table: usersTable, match: "EXISTS (SELECT 1 FROM task_user l WHERE l.task_id = r.id AND l.user_id = t.id)"},
			linkedRecords("companies", "task", "company"),
			linkedRecords("people", "task", "people"),
			linkedRecords("opportunities", "task", "opportunity"),
		},
	},
	{
		Type: "note", Table: "notes", Title: "Nota", List: "list-notes-tool", Get: "get-note-tool", Create: "create-note-tool",
		name: "title", links: recordLinks,
		relations: []relation{
			creatorRelation,
			linkedRecords("companies", "note", "company"),
			linkedRecords("people", "note", "people"),
			linkedRecords("opportunities", "note", "opportunity"),
		},
	},
}

// Entities are the five kinds of record.
func Entities() []Entity { return slices.Clone(entities) }

// EntityOf finds a kind of record by its Type.
func EntityOf(morph string) (Entity, bool) {
	i := slices.IndexFunc(entities, func(e Entity) bool { return e.Type == morph })
	if i < 0 {
		return Entity{}, false
	}
	return entities[i], true
}

// Match is the code of the custom field an import finds a record of this kind by, empty where there is none.
func (e Entity) Match() string { return e.match }

// FilterNames are what a filter can name at its top, in the order a refusal gives them.
func (e Entity) FilterNames() []string {
	var names []string
	for _, native := range nativeFilters(e) {
		names = append(names, native.name)
	}
	return append(names, "custom_fields", "$and", "$or", "$not")
}

func entityOfTable(table string) *Entity {
	return &entities[slices.IndexFunc(entities, func(e Entity) bool { return e.Table == table })]
}

// included is one thing asked beside a record: a relation's rows, their count, or whether there are
// any, which adds nothing to the answer.
type included struct {
	relation     relation
	rows, counts bool
}

// includeNames are what a list can be asked with.
func (e Entity) includeNames() []string {
	var names, counts []string
	for _, r := range e.relations {
		if r.ofActivity() {
			counts = append(counts, r.include+"Count")
			continue
		}
		names = append(names, r.include, r.include+"Count", r.include+"Exists")
	}
	return append(names, counts...)
}

// Includes are the names the tools advertise, each as it is sent: of a list of related records a page takes
// only the count, a single record the records.
func (e Entity) Includes(single bool) []string {
	var names, counts []string
	for _, r := range e.relations {
		if single || !r.many() {
			names = append(names, r.include)
		} else {
			counts = append(counts, r.include+"Count")
		}
	}
	return append(names, counts...)
}

// include reads one name asked beside a record; single is false in a list. A list name of a relation
// that only a single record reads answers that relation with nothing asked of it, and false.
func (e Entity) include(name string, single bool) (included, bool) {
	for _, r := range e.relations {
		suffix, ok := strings.CutPrefix(name, r.include)
		switch {
		case !ok:
		case suffix == "":
			if single || (!r.many() && !r.ofActivity()) {
				return included{relation: r, rows: true, counts: r.many()}, true
			}
			return included{relation: r}, false
		case suffix == "Count":
			return included{relation: r, counts: true}, true
		case suffix == "Exists" && !r.ofActivity():
			return included{relation: r}, true
		}
	}
	return included{}, false
}

// alsoAsked adds one thing to those asked. What is asked again of a relation costs nothing more.
func alsoAsked(asked []included, one included) []included {
	for i := range asked {
		if asked[i].relation.include == one.relation.include {
			asked[i].rows = asked[i].rows || one.rows
			asked[i].counts = asked[i].counts || one.counts
			return asked
		}
	}
	return append(asked, one)
}

// attribute is the name of a relation's count among the attributes.
func (r relation) attribute() string {
	if r.include == "accountOwner" {
		return "account_owner_count"
	}
	return r.include + "_count"
}
