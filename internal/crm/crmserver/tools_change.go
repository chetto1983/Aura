package crmserver

// The tools that change, link and delete what is in the CRM.

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm"
)

// hintsOfAChange say that a second call changes nothing more and that nothing is lost.
func hintsOfAChange() mcp.ToolAnnotations {
	kept := false
	return mcp.ToolAnnotations{IdempotentHint: true, DestructiveHint: &kept}
}

func idProperty() *jsonschema.Schema { return property("string", "The record's id.") }

// gone says of a record that is not there what a person can read, any other failure as it is.
func gone(entity crm.Entity, err error) error {
	if errors.Is(err, crm.ErrNotFound) {
		return inputError("%s non trovata o cancellata.", entity.Title)
	}
	return err
}

func addChangeTools(server *mcp.Server, store *crm.Store) {
	for _, entity := range crm.Entities() {
		addUpdateTool(server, store, entity)
		addDeleteTool(server, store, entity)
	}
	for _, morph := range []string{"task", "note"} {
		entity, _ := crm.EntityOf(morph)
		addLinkTool(server, store, entity, true)
		addLinkTool(server, store, entity, false)
	}
}

func addUpdateTool(server *mcp.Server, store *crm.Store, entity crm.Entity) {
	properties := writeProperties(entity)
	properties["id"] = idProperty()
	addWriteTool(server, &mcp.Tool{
		Name: strings.Replace(entity.Create, "create-", "update-", 1),
		Description: "Change " + singulars[entity.Type] + " of the team CRM. Only what is sent changes: send the fields to " +
			"change and nothing else. null empties a field. A list replaces the whole one: send the phones, emails and linked ids " +
			"that stay too; [] removes them all. " +
			"A text sent again keeps each file's link as `[name](address)`, or the file is lost.",
		InputSchema: object(properties, "id"),
	}, hintsOfAChange(), func(ctx context.Context, caller crm.Caller, origin crm.Origin, args arguments) (any, error) {
		id, err := args.text("id")
		if err != nil {
			return nil, err
		}
		delete(args, "id")
		write, err := args.written(entity)
		if err != nil {
			return nil, err
		}
		record, err := store.Update(ctx, caller, origin, entity, id, write)
		if err != nil {
			return nil, gone(entity, err)
		}
		return shown{Data: record}, nil
	})
}

// deleted is what a delete answers: enough to say which record went.
type deleted struct {
	Deleted bool   `json:"deleted"`
	ID      string `json:"id"`
	Message string `json:"message"`
	Name    string `json:"name"`
	Type    string `json:"type"`
}

// deleteTitles head the approval card of a delete, which a person reads.
var deleteTitles = map[string]string{
	"company": "Elimina un'azienda", "people": "Elimina una persona", "opportunity": "Elimina una trattativa",
	"task": "Elimina un'attività", "note": "Elimina una nota",
}

func addDeleteTool(server *mcp.Server, store *crm.Store, entity crm.Entity) {
	lost := true
	addWriteTool(server, &mcp.Tool{
		Name:  strings.Replace(entity.Create, "create-", "delete-", 1),
		Title: deleteTitles[entity.Type],
		Description: "Delete " + singulars[entity.Type] + " of the team CRM by its id. Nobody can bring it back from here. " +
			"What is linked to it stays.",
		InputSchema: object(map[string]*jsonschema.Schema{"id": idProperty()}, "id"),
	}, mcp.ToolAnnotations{DestructiveHint: &lost}, func(ctx context.Context, caller crm.Caller, origin crm.Origin, args arguments) (any, error) {
		id, err := args.text("id")
		if err != nil {
			return nil, err
		}
		name, err := store.Delete(ctx, caller, origin, entity, id)
		if err != nil {
			return nil, gone(entity, err)
		}
		kind := entity.Type
		if kind == "people" {
			kind = "person"
		}
		return deleted{
			Deleted: true, ID: id, Name: name, Type: kind,
			Message: strings.ToUpper(kind[:1]) + kind[1:] + " '" + name + "' has been deleted.",
		}, nil
	})
}

// linkedAnswer is what an attach or a detach answers: the record, and how many it is linked to.
type linkedAnswer struct {
	Data struct {
		ID         string         `json:"id"`
		Type       string         `json:"type"`
		Attributes map[string]any `json:"attributes"`
	} `json:"data"`
	Counts map[string]any `json:"relationship_counts"`
}

func addLinkTool(server *mcp.Server, store *crm.Store, entity crm.Entity, add bool) {
	name, description := "attach-"+entity.Type+"-to-entities-tool", "Link a "+entity.Type+" of the team CRM to more records"
	if !add {
		name, description = "detach-"+entity.Type+"-from-entities-tool", "Remove links of a "+entity.Type+" of the team CRM"
	}
	properties := map[string]*jsonschema.Schema{"id": idProperty()}
	for argument, schema := range writeProperties(entity) {
		if strings.HasSuffix(argument, "_ids") {
			properties[argument] = schema
		}
	}
	lists := slices.DeleteFunc(slices.Sorted(maps.Keys(properties)), func(argument string) bool { return argument == "id" })
	addWriteTool(server, &mcp.Tool{
		Name:        name,
		Description: description + ". Give at least one of " + strings.Join(lists, ", ") + "; the other links stay.",
		InputSchema: object(properties, "id"),
	}, hintsOfAChange(), func(ctx context.Context, caller crm.Caller, origin crm.Origin, args arguments) (any, error) {
		id, err := args.text("id")
		if err != nil {
			return nil, err
		}
		delete(args, "id")
		raw := make(map[string]json.RawMessage, len(args))
		for argument, value := range args {
			if raw[argument], err = json.Marshal(value); err != nil {
				return nil, err
			}
		}
		links, err := crm.ParseLinks(entity, raw)
		if err != nil {
			return nil, err
		}
		record, err := store.Link(ctx, caller, origin, entity, id, links, add)
		if err != nil {
			return nil, gone(entity, err)
		}
		answer := linkedAnswer{Counts: map[string]any{}}
		answer.Data.ID, answer.Data.Type, answer.Data.Attributes = record.ID, record.Type, record.Attributes
		for _, argument := range lists {
			// The people of a task are its assignees; the other lists are named after their records.
			kind := map[string]string{
				"company_ids": "companies", "people_ids": "people", "opportunity_ids": "opportunities", "assignee_ids": "assignees",
			}[argument]
			answer.Counts[kind] = record.Attributes[kind+"_count"]
		}
		return answer, nil
	})
}
