package mcptools

// CRMEntity is one kind of record in the team CRM (Relaticle, docker/aura-crm): the operator's word
// for it on a card, its name in get-crm-schema-tool, the attribute that names a record (Relaticle's
// app/Http/Resources/V1/*Resource.php: tasks and notes have a title, the rest a name), the tools
// that read and write it, and the fields the cockpit may write. The delete card and the cockpit
// both read this one table.
type CRMEntity struct {
	Label, SchemaType, NameField       string
	List, Show, Create, Update, Delete string
	// Writes is what the cockpit's create and update may carry, each with the JSON kind its tool's
	// schema declares. An entity without it is not writable from the cockpit yet.
	Writes map[string]crmArgKind
	// Upsert is Relaticle's REST upsert route under /api/v1, and MatchField the custom field marked
	// unique it matches on (the seeded workspace: emails, domains). Empty: no import.
	Upsert, MatchField string
}

// crmArgKind is the JSON kind of a written field.
type crmArgKind int

const (
	crmString crmArgKind = iota + 1
	crmStringOrNull
	crmObject
	crmStringList
)

// crmLinked is what a note or a task carries besides its fields: the records it is linked to, each
// list of ids as create-note-tool and create-task-tool declare it. An update replaces a list it
// carries, so the cockpit sends one only on a create.
func crmLinked(fields map[string]crmArgKind) map[string]crmArgKind {
	fields["company_ids"] = crmStringList
	fields["people_ids"] = crmStringList
	fields["opportunity_ids"] = crmStringList
	return fields
}

var crmEntities = map[string]CRMEntity{
	"companies": {
		Label: "azienda", SchemaType: "company", NameField: "name",
		List: "list-companies-tool", Show: "get-company-tool", Create: "create-company-tool",
		Update: "update-company-tool", Delete: "delete-company-tool",
		Writes: map[string]crmArgKind{"name": crmString, "account_owner_id": crmStringOrNull, "custom_fields": crmObject},
		Upsert: "companies/upsert", MatchField: "domains",
	},
	"people": {
		Label: "persona", SchemaType: "people", NameField: "name",
		List: "list-people-tool", Show: "get-people-tool", Create: "create-people-tool",
		Update: "update-people-tool", Delete: "delete-people-tool",
		Writes: map[string]crmArgKind{"name": crmString, "company_id": crmString, "custom_fields": crmObject},
		Upsert: "people/upsert", MatchField: "emails",
	},
	"opportunities": {
		Label: "trattativa", SchemaType: "opportunity", NameField: "name",
		List: "list-opportunities-tool", Show: "get-opportunity-tool", Create: "create-opportunity-tool",
		Update: "update-opportunity-tool", Delete: "delete-opportunity-tool",
		Writes: map[string]crmArgKind{"name": crmString, "company_id": crmString, "contact_id": crmString, "custom_fields": crmObject},
	},
	"tasks": {
		Label: "attività", SchemaType: "task", NameField: "title",
		List: "list-tasks-tool", Show: "get-task-tool", Create: "create-task-tool",
		Update: "update-task-tool", Delete: "delete-task-tool",
		Writes: crmLinked(map[string]crmArgKind{"title": crmString, "custom_fields": crmObject, "assignee_ids": crmStringList}),
	},
	"notes": {
		Label: "nota", SchemaType: "note", NameField: "title",
		List: "list-notes-tool", Show: "get-note-tool", Create: "create-note-tool",
		Update: "update-note-tool", Delete: "delete-note-tool",
		Writes: crmLinked(map[string]crmArgKind{"title": crmString, "custom_fields": crmObject}),
	},
}

// crmEntityDeletedBy finds the entity a delete tool removes.
func crmEntityDeletedBy(tool string) (CRMEntity, bool) {
	for _, entity := range crmEntities {
		if entity.Delete == tool {
			return entity, true
		}
	}
	return CRMEntity{}, false
}
