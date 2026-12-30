package crmserver

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm"
)

// plurals is how a tool's description names the records of each kind.
var plurals = map[string]string{
	"company": "companies", "people": "people", "opportunity": "deals", "task": "tasks", "note": "notes",
}

// filterExamples are a filter of each kind that works on a new installation, with what it asks.
var filterExamples = map[string][2]string{
	"company": {"named Acme or with the site acme.com",
		`{"$or":[{"name":{"$contains":"acme"}},{"custom_fields":{"domains":{"$has_any":["acme.com"]}}}]}`},
	"people": {"by email address", `{"custom_fields":{"emails":{"$has_any":["anna@acme.com"]}}}`},
	"opportunity": {"of 10000 or more, with nothing saved on them for 30 days",
		`{"stale_days":{"$gte":30},"custom_fields":{"amount":{"$gte":10000}}}`},
	"task": {"mine, due before October 2026",
		`{"assigned_to_me":{"$eq":true},"custom_fields":{"due_date":{"$lt":"2026-10-01"}}}`},
	"note": {"about one company, written since October 2026",
		`{"companies":{"$in":["01j8z4y6t5q2m9n3b7k1w0x8vd"]},"created_at":{"$gte":"2026-10-01"}}`},
}

// filterProperty says what a filter on a kind of record is made of.
func filterProperty(entity crm.Entity) *jsonschema.Schema {
	example := filterExamples[entity.Type]
	return property("object", "Conditions that must all hold: each name with an object of operators. Names: "+
		strings.Join(entity.FilterNames(), ", ")+". Custom fields go under custom_fields by their code; $and and $or take a list "+
		"of such objects, $not takes one. Linked records and colleagues are named by id. A day such as 2026-10-01 is a whole day. "+
		"get-crm-schema-tool gives the custom fields and the operators of each. Example, "+example[0]+": "+example[1])
}

// object is the input schema a tool advertises; what is accepted is checked by its handler.
func object(properties map[string]*jsonschema.Schema, required ...string) *jsonschema.Schema {
	return &jsonschema.Schema{Type: "object", Properties: properties, Required: required}
}

func property(kind, description string) *jsonschema.Schema {
	return &jsonschema.Schema{Type: kind, Description: description}
}

func includeProperty(description string) *jsonschema.Schema {
	include := property("array", description)
	include.Items = &jsonschema.Schema{Type: "string"}
	return include
}

func addRecordTools(server *mcp.Server, store *crm.Store) {
	var types []string
	for _, entity := range crm.Entities() {
		types = append(types, entity.Type)
		addListTool(server, store, entity)
		addGetTool(server, store, entity)
	}
	addSchemaTool(server, store, types)
}

func addListTool(server *mcp.Server, store *crm.Store, entity crm.Entity) {
	rows, lists := entity.Includes()
	addReadTool(server, &mcp.Tool{
		Name: entity.List,
		Description: "List the " + plurals[entity.Type] + " of the team CRM, newest first, one page at a time. " +
			"To find some of them use filter; to look for a word anywhere in the CRM, search.",
		InputSchema: object(map[string]*jsonschema.Schema{
			"filter": filterProperty(entity),
			"sort": {Type: "object", Description: "Order, such as {\"field\":\"created_at\",\"direction\":\"desc\"}.",
				Required: []string{"field"}, Properties: map[string]*jsonschema.Schema{
					"field": property("string", "A native or custom field."), "direction": property("string", "asc or desc."),
				}},
			"include":  includeProperty("Related: " + strings.Join(rows, ", ") + "; only counted, as " + lists[0] + "Count: " + strings.Join(lists, ", ") + "."),
			"per_page": property("integer", "Records per page, at most 25; 15 if left out."),
			"page":     property("integer", "Page number, from 1."),
		}),
	}, func(ctx context.Context, caller crm.Caller, args arguments) (any, error) {
		query, err := args.listQuery()
		if err != nil {
			return nil, err
		}
		return store.List(ctx, caller, entity, query)
	})
}

// shown is what get answers: the record, and how much of each of its lists came.
type shown struct {
	Data crm.Record                `json:"data"`
	Meta map[string]crm.Truncation `json:"relationship_meta,omitempty"`
}

func addGetTool(server *mcp.Server, store *crm.Store, entity crm.Entity) {
	rows, lists := entity.Includes()
	include := includeProperty("Related: " + strings.Join(slices.Concat(rows, lists), ", ") +
		". At most 25 of each, and how many there are.")
	addReadTool(server, &mcp.Tool{
		Name:        entity.Get,
		Description: "Read one of the CRM's " + plurals[entity.Type] + " by its id, with the related records asked for.",
		InputSchema: object(map[string]*jsonschema.Schema{
			"id": property("string", "The record's id."), "include": include,
		}, "id"),
	}, func(ctx context.Context, caller crm.Caller, args arguments) (any, error) {
		id, err := args.text("id")
		if err != nil {
			return nil, err
		}
		names, err := args.names("include")
		if err != nil {
			return nil, err
		}
		record, err := store.Get(ctx, caller, entity, id, names)
		if errors.Is(err, crm.ErrNotFound) {
			return nil, inputError("%s non trovata o cancellata.", entity.Title)
		}
		if err != nil {
			return nil, err
		}
		return shown{Data: record, Meta: record.Truncation}, nil
	})
}

func addSchemaTool(server *mcp.Server, store *crm.Store, types []string) {
	known := strings.Join(types, ", ")
	addReadTool(server, &mcp.Tool{
		Name: "get-crm-schema-tool",
		Description: "What one kind of CRM record holds: its fields, custom fields and their options, " +
			"what can be filtered and what can be asked beside it.",
		InputSchema: object(map[string]*jsonschema.Schema{"entity_type": property("string", "One of: "+known+".")}, "entity_type"),
	}, func(ctx context.Context, caller crm.Caller, args arguments) (any, error) {
		name, err := args.text("entity_type")
		if err != nil {
			return nil, err
		}
		entity, ok := crm.EntityOf(name)
		if !ok {
			return nil, inputError("Tipo di record sconosciuto: %q. Ammessi: %s.", name, known)
		}
		return store.Schema(ctx, caller, entity)
	})
}
