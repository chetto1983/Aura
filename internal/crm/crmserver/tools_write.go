package crmserver

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chetto1983/aura/internal/crm"
)

// errNotSaved is all a caller learns of a save that failed. The connection may have gone just as the save
// was confirmed, so that a second try could make a second record.
var errNotSaved = errors.New("Il CRM non è riuscito a salvare. Prima di riprovare controlla se il salvataggio c'è già.") //nolint:staticcheck,revive // read by people, in the cockpit

// writer answers one call of a tool that saves for a person.
type writer func(ctx context.Context, caller crm.Caller, origin crm.Origin, args arguments) (any, error)

// addWriteTool serves a tool that saves. hints say what a second call does and whether anything is lost:
// what it changes stays in the team's register, so none reaches the outside world.
func addWriteTool(server *mcp.Server, tool *mcp.Tool, hints mcp.ToolAnnotations, answer writer) {
	closed := false
	hints.OpenWorldHint = &closed
	tool.Annotations = &hints
	serveTool(server, tool, toSayOfASave, func(ctx context.Context, caller crm.Caller, headers http.Header, args arguments) (any, error) {
		return answer(ctx, caller, originOf("mcp", headers), args)
	})
}

// toSayOfASave is toSay for what was to be saved.
func toSayOfASave(ctx context.Context, asked string, err error) error {
	if correctable, ok := errors.AsType[*crm.InputError](err); ok {
		return correctable
	}
	if ctx.Err() == nil {
		slog.Error("crm: a save failed", "asked", asked, "error", err)
	}
	return errNotSaved
}

// The headers Aura's bridge sends on its agent's calls and on nothing else
// (internal/agent/mcptools/bridge_actor.go).
const (
	runHeader   = "X-Aura-Actor-Run-Id"
	actorHeader = "X-Aura-Actor-Role"
)

var runID = regexp.MustCompile(`^[0-9A-Za-z._:-]{1,128}$`)

// originOf reads which run of the agent a call is, none when the headers do not name one as Aura does.
func originOf(source string, headers http.Header) crm.Origin {
	run, actor := headers.Get(runHeader), headers.Get(actorHeader)
	if !runID.MatchString(run) || actor != "parent" && actor != "worker" {
		return crm.Origin{Source: source}
	}
	return crm.Origin{Source: source, RunID: run, ActorRole: actor}
}

// argumentTexts describe the arguments of a write.
var argumentTexts = map[string]string{
	"name":             "Its name, 255 characters at most.",
	"title":            "Its title, 255 characters at most.",
	"account_owner_id": "Id of the colleague responsible, as who-ami-tool gives it.",
	"company_id":       "Id of its company.",
	"contact_id":       "Id of the person to talk to.",
	"company_ids":      "Ids of the companies it is about.",
	"people_ids":       "Ids of the people it is about.",
	"opportunity_ids":  "Ids of the deals it is about.",
	"assignee_ids":     "Ids of the colleagues who have to do it, as who-ami-tool gives them.",
	"custom_fields": "The other fields, each by its code with its value. get-crm-schema-tool gives the codes, how each " +
		"value is written and the choices, which are named by label or id. A phone number without a country code is Italian. A phone or link field takes a list " +
		"of up to 5 values; the schema says how many any other list takes.",
}

// writeProperties are the arguments of a write of an entity.
func writeProperties(entity crm.Entity) map[string]*jsonschema.Schema {
	properties := map[string]*jsonschema.Schema{}
	for _, name := range entity.Accepted() {
		kind := "string"
		switch {
		case name == "custom_fields":
			kind = "object"
		case strings.HasSuffix(name, "_ids"):
			kind = "array"
		}
		properties[name] = property(kind, argumentTexts[name])
		if kind == "array" {
			properties[name].Items = &jsonschema.Schema{Type: "string"}
		}
	}
	return properties
}

// written are the arguments of a write, each value in the JSON it is read from.
func (a arguments) written(entity crm.Entity) (crm.Write, error) {
	raw := make(map[string]json.RawMessage, len(a))
	for name, value := range a {
		text, err := json.Marshal(value)
		if err != nil {
			return crm.Write{}, err
		}
		raw[name] = text
	}
	return crm.ParseWrite(entity, raw)
}

// singulars is how a tool's description names one record of each kind.
var singulars = map[string]string{
	"company": "a company", "people": "a person", "opportunity": "a deal", "task": "a task", "note": "a note",
}

func addCreateTools(server *mcp.Server, store *crm.Store) {
	for _, entity := range crm.Entities() {
		kept := false
		addWriteTool(server, &mcp.Tool{
			Name: entity.Create,
			Description: "Add " + singulars[entity.Type] + " to the team CRM. A second call adds a second one: " +
				"look for it first when it may be there already.",
			InputSchema: object(writeProperties(entity), entity.Accepted()[0]),
		}, mcp.ToolAnnotations{DestructiveHint: &kept}, func(ctx context.Context, caller crm.Caller, origin crm.Origin, args arguments) (any, error) {
			write, err := args.written(entity)
			if err != nil {
				return nil, err
			}
			record, err := store.Create(ctx, caller, origin, entity, write)
			return shown{Data: record}, err
		})
	}
}
