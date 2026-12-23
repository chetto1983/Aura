package mcptools

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"

	"github.com/chetto1983/aura/internal/mcp"
)

const (
	crmSchemaTool    = "get-crm-schema-tool"
	crmAggregateTool = "aggregate-opportunities-tool"
	crmActivityTool  = "list-activity-tool"
	// crmHistoryDays is the most history Relaticle's activity tool reads back (ListActivityTool::MAX_DAYS).
	crmHistoryDays = 30
)

// crmWorkspaceTools are the verbs that take no entity: three read across the workspace, two upload
// a file to it.
var crmWorkspaceTools = map[string]string{
	mcp.CRMSearch:     "search",
	mcp.CRMAccount:    "who-ami-tool",
	mcp.CRMSummary:    "get-crm-summary-tool",
	mcp.CRMUploadURL:  "create-upload-url",
	mcp.CRMUploadFile: "upload-file",
}

// crmRoute maps an entity and a verb to the one tool it may reach, with the arguments the route
// fixes itself. Nothing the browser sends can name a tool: what is not here is not reachable.
func crmRoute(entity, verb string) (string, map[string]any, bool) {
	if tool, ok := crmWorkspaceTools[verb]; ok {
		return tool, nil, entity == ""
	}
	e, ok := crmEntities[entity]
	if !ok {
		return "", nil, false
	}
	switch verb {
	case mcp.CRMList:
		return e.List, nil, true
	case mcp.CRMShow:
		return e.Show, nil, true
	case mcp.CRMSchema:
		return crmSchemaTool, map[string]any{"entity_type": e.SchemaType}, true
	case mcp.CRMPipeline:
		if entity == "opportunities" {
			return crmAggregateTool, map[string]any{"group_by": "stage"}, true
		}
	case mcp.CRMHistory:
		return crmActivityTool, map[string]any{"record_type": e.SchemaType, "days": crmHistoryDays}, true
	case mcp.CRMCreate:
		return e.Create, nil, e.Writes != nil
	case mcp.CRMUpdate:
		return e.Update, nil, e.Writes != nil
	case mcp.CRMDelete:
		return e.Delete, nil, e.Writes != nil
	}
	return "", nil, false
}

// CRMCaller runs the cockpit's CRM calls on the `crm` mount. The mount comes and goes with the
// operator's install, so host is asked on every call. The call runs on the session of the
// identity in ctx, as the agent's calls do (identitySessionPool): Relaticle names that person as
// the writer.
type CRMCaller struct {
	host func() *MountedServer
}

// NewCRMCaller returns a caller that asks host for the `crm` mount on every call.
func NewCRMCaller(host func() *MountedServer) CRMCaller {
	return CRMCaller{host: host}
}

// Call reaches the table's tool for entity and verb. The route's own arguments win over args.
func (c CRMCaller) Call(ctx context.Context, entity, verb string, args map[string]any) (mcp.ToolPayload, error) {
	tool, fixed, ok := crmRoute(entity, verb)
	if !ok {
		return mcp.ToolPayload{}, mcp.ErrCRMNoRoute
	}
	var host *MountedServer
	if c.host != nil {
		host = c.host()
	}
	if host == nil || !host.servesRecipe(mcp.SourceRecipeCRM) {
		return mcp.ToolPayload{}, mcp.ErrCRMUnavailable
	}
	if verb == mcp.CRMCreate || verb == mcp.CRMUpdate || verb == mcp.CRMDelete {
		if err := crmCheckWrite(crmEntities[entity], verb, args); err != nil {
			return mcp.ToolPayload{}, err
		}
	}
	call := make(map[string]any, len(args)+len(fixed))
	maps.Copy(call, args)
	delete(call, mcp.CRMSearchArg)
	if verb == mcp.CRMList {
		crmSearch(crmEntities[entity], call, args[mcp.CRMSearchArg])
	}
	maps.Copy(call, fixed)
	return host.CallTool(ctx, tool, call)
}

// crmCheckWrite admits only the fields the entity's write takes, each of the JSON kind its tool
// declares; an update also carries the record's id, and a delete the id alone. Relaticle then
// judges the values themselves.
func crmCheckWrite(entity CRMEntity, verb string, args map[string]any) error {
	writes := entity.Writes
	if verb == mcp.CRMDelete {
		writes = nil
	}
	for field, value := range args {
		kind, ok := writes[field]
		if field == "id" && verb != mcp.CRMCreate {
			kind, ok = crmString, true
		}
		if !ok || !crmKindIs(kind, value) {
			return fmt.Errorf("%w: %s", mcp.ErrCRMBadArgument, field)
		}
	}
	return nil
}

func crmKindIs(kind crmArgKind, value any) bool {
	raw, err := json.Marshal(value)
	if err != nil || len(raw) == 0 {
		return false
	}
	switch raw[0] {
	case '"':
		return kind == crmString || kind == crmStringOrNull
	case 'n':
		return kind == crmStringOrNull
	case '{':
		return kind == crmObject
	case '[':
		var items []any
		return kind == crmStringList && json.Unmarshal(raw, &items) == nil && crmAllStrings(items)
	}
	return false
}

func crmAllStrings(items []any) bool {
	for _, item := range items {
		if _, ok := item.(string); !ok {
			return false
		}
	}
	return true
}

// crmSearch adds a search on the field that names the record to the list's filter.
func crmSearch(entity CRMEntity, call map[string]any, q any) {
	text, _ := q.(string)
	if text == "" {
		return
	}
	match := map[string]any{entity.NameField: map[string]any{"$contains": text}}
	if filter, ok := call["filter"]; ok {
		call["filter"] = map[string]any{"$and": []any{filter, match}}
		return
	}
	call["filter"] = match
}

// servesRecipe reports whether this mount is the shipped recipe source: a server the operator
// added under the name `crm` or `mail` is not the team CRM or the person's own mail.
func (s *MountedServer) servesRecipe(source string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, bt := range s.bridged {
		return bt.policy.recipeSource == source
	}
	return false
}
