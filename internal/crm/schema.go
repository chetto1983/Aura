package crm

import (
	"context"
	"fmt"
)

// Schema is what a kind of record holds and can be filtered by, its custom fields in the order
// people see them.
type Schema struct {
	Entity           string   `json:"entity"`
	Description      string   `json:"description"`
	Fields           Object   `json:"fields"`
	CustomFields     Object   `json:"custom_fields"`
	FilterableFields Object   `json:"filterable_fields"`
	Relationships    []string `json:"relationships"`
	Writable         Object   `json:"writable_relationships,omitempty"`
	ToolsHint        string   `json:"tools_hint,omitempty"`
	Aggregates       Object   `json:"aggregate_includes"`
	Usage            string   `json:"usage"`
}

type nativeField struct {
	Type        string `json:"type"`
	Required    bool   `json:"required"`
	Description string `json:"description,omitempty"`
}

type customField struct {
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Required    bool           `json:"required"`
	InputFormat string         `json:"input_format"`
	Example     any            `json:"example"`
	Options     []schemaOption `json:"options,omitempty"`
}

type schemaOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// entityText is what the schema says of one kind of record beyond its fields.
type entityText struct {
	description string
	fields      Object
	toolsHint   string
	writable    Object
}

var (
	requiredText = nativeField{Type: "string", Required: true}
	optionalText = nativeField{Type: "string"}
)

func pointer(description string) nativeField {
	return nativeField{Type: "string", Description: description}
}

func writableIDs(of, description string) Pair {
	return Pair{of + "_ids", map[string]string{"type": "array of string IDs", "description": description}}
}

// links are the relationships a task or a note is written with.
func links(entity string) Object {
	const how = " Leave it out to keep them as they are; [] removes them all."
	return Object{
		writableIDs("company", "Ids of the companies the "+entity+" is about."+how),
		writableIDs("people", "Ids of the people the "+entity+" is about."+how),
		writableIDs("opportunity", "Ids of the deals the "+entity+" is about."+how),
	}
}

func linkHint(entity string) string {
	return "A " + entity + " can be about companies, people and deals: read them with include on the single " + entity +
		", or filter the list by their ids."
}

var entityTexts = map[string]entityText{
	"company": {
		description: "Organisations the team deals with.",
		fields:      Object{{"name", requiredText}, {"account_owner_id", pointer("Id of the colleague responsible, as who-ami-tool gives it.")}},
	},
	"people": {
		description: "People the team is in contact with.",
		fields:      Object{{"name", requiredText}, {"company_id", pointer("Id of the company the person works for.")}},
	},
	"opportunity": {
		description: "Deals the team is working on.",
		fields:      Object{{"name", requiredText}, {"company_id", optionalText}, {"contact_id", pointer("Id of the person to talk to.")}},
	},
	"task": {
		description: "Things to do, with who has to do them.",
		fields:      Object{{"title", requiredText}},
		toolsHint:   linkHint("task"),
		writable: append(links("task"), Pair{"assignee_ids", map[string]string{
			"type": "array of user IDs", "description": "Ids of the colleagues who have to do the task, as who-ami-tool gives them.",
		}}),
	},
	"note": {
		description: "Notes about companies, people and deals.",
		fields:      Object{{"title", requiredText}},
		toolsHint:   linkHint("note"),
		writable:    links("note"),
	},
}

const schemaUsage = "Custom fields are read under \"custom_fields\", by the codes listed here. The list tools take " +
	"\"filter\": native fields and relations at its top, custom fields under filter.custom_fields, each with an object " +
	"of the operators filterable_fields gives it. All must hold, unless they are in the list of an $or. At most 20 " +
	"conditions, 3 levels of $and, $or and $not, 100 values in a list. $contains, $starts_with and $ends_with ignore " +
	"letter case, $eq on a text does not. $not, $not_in and $has_none also match records where the field is empty. A " +
	"link to a deleted record counts as none. Example: {\"created_at\":{\"$gte\":\"2026-01-01\"}," +
	"\"creation_source\":{\"$in\":[\"api\"]}}."

// Schema answers what a kind of record holds.
func (s *Store) Schema(ctx context.Context, c Caller, e Entity) (Schema, error) {
	fields, err := s.fields(ctx, c.WorkspaceID)
	if err != nil {
		return Schema{}, err
	}
	of := fields[e.Type]
	text := entityTexts[e.Type]
	schema := Schema{
		Entity: e.Type, Description: text.description, Fields: text.fields, ToolsHint: text.toolsHint, Writable: text.writable,
		CustomFields: Object{}, FilterableFields: filterable(e, of), Relationships: []string{}, Aggregates: Object{}, Usage: schemaUsage,
	}
	for _, f := range of {
		schema.CustomFields = append(schema.CustomFields, Pair{f.Code, described(e, f)})
	}
	for _, r := range e.relations {
		schema.Relationships = append(schema.Relationships, r.include)
		if said := countedAs(r); said != "" {
			schema.Aggregates = append(schema.Aggregates, Pair{r.include + "Count", said})
		}
	}
	return schema, nil
}

// countedAs is what the count of a list says it counts; a single row has no count worth naming.
func countedAs(r relation) string {
	if !r.many() {
		return ""
	}
	switch r.include {
	case "assignees":
		return "how many people have to do it"
	case "tasks", "notes":
		return "how many " + r.include + " are about it"
	}
	return "how many " + r.include + " it is linked to"
}

// checklists is what a task's rich text says beyond any other's.
const checklists = "; items such as \"- [ ]\" and \"- [x]\" are a checklist, read as li[data-type=\"taskItem\"] with data-checked"

func described(e Entity, f field) customField {
	kind := fieldKinds[f.Type]
	said := customField{Name: f.Name, Type: f.Type, Required: f.Required, InputFormat: kind.inputFormat, Example: kind.example}
	if e.Type == "task" && f.Type == richType {
		said.InputFormat += checklists
	}
	if most := f.limit(); most > 0 && kind.column == jsonColumn {
		said.InputFormat += fmt.Sprintf("; at most %d", most)
	}
	for _, o := range f.Options {
		said.Options = append(said.Options, schemaOption{ID: o.ID, Label: o.Name, Description: o.Description})
	}
	if kind.choice && len(f.Options) > 0 {
		said.Example = f.Options[0].Name
		if kind.column == jsonColumn {
			said.Example = []string{f.Options[0].Name}
		}
	}
	return said
}
