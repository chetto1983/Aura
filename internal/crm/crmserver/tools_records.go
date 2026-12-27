package crmserver

import (
	"context"
	"errors"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm"
)

// plurals is how a tool's description names the records of each kind.
var plurals = map[string]string{
	"company": "companies", "people": "people", "opportunity": "deals", "task": "tasks", "note": "notes",
}

// object is the input schema a tool advertises; what is accepted is checked by its handler.
func object(properties map[string]*jsonschema.Schema, required ...string) *jsonschema.Schema {
	return &jsonschema.Schema{Type: "object", Properties: properties, Required: required}
}

func property(kind, description string) *jsonschema.Schema {
	return &jsonschema.Schema{Type: kind, Description: description}
}

func includeProperty() *jsonschema.Schema {
	include := property("array", "Related records to return beside each record, or their counts, such as creator or notesCount.")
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
	addReadTool(server, &mcp.Tool{
		Name: entity.List,
		Description: "List the " + plurals[entity.Type] + " of the team CRM, newest first, one page at a time. " +
			"get-crm-schema-tool says what can be asked of them.",
		InputSchema: object(map[string]*jsonschema.Schema{
			"filter": property("object", "Conditions, as get-crm-schema-tool lists them in filterable_fields."),
			"sort": {Type: "object", Description: "Order, such as {\"field\":\"created_at\",\"direction\":\"desc\"}.",
				Required: []string{"field"}, Properties: map[string]*jsonschema.Schema{
					"field": property("string", "A native or custom field."), "direction": property("string", "asc or desc."),
				}},
			"include":  includeProperty(),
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
	include := includeProperty()
	include.Description += " A list holds at most 25 records and says how many there are."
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
			return nil, inputError("%s non trovata o cancellata: nessun record con id [%s].", entity.Title, id)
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
