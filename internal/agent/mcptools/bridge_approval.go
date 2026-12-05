package mcptools

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// crmDeleteTarget is what a CRM delete's card names: the record's kind in the operator's words,
// the show tool that reads it, and the attribute that names it (Relaticle's
// app/Http/Resources/V1/*Resource.php: tasks and notes have a title, the rest a name).
type crmDeleteTarget struct {
	label, showTool, nameField string
}

var crmDeleteTargets = map[string]crmDeleteTarget{
	"delete-company-tool":     {"azienda", "get-company-tool", "name"},
	"delete-people-tool":      {"persona", "get-people-tool", "name"},
	"delete-opportunity-tool": {"trattativa", "get-opportunity-tool", "name"},
	"delete-task-tool":        {"attività", "get-task-tool", "title"},
	"delete-note-tool":        {"nota", "get-note-tool", "title"},
}

// crmTargetNameRunes leaves room on the gateway's 120-rune line for the label and the 26-rune id.
const crmTargetNameRunes = 70

// crmDescribeTimeout bounds the read the card waits on. A slower CRM gets a card with the id only.
const crmDescribeTimeout = 5 * time.Second

// DescribeForApproval names the record a CRM delete removes, for the operator asked to approve
// it (tools.ApprovalDescriber): "trattativa «Impianto fotovoltaico» · <id>". The card otherwise
// shows only the argument key "id". The record is read with the same identity's session, through
// the matching show tool. When it cannot be read the card still names the kind and the id: the
// delete fails on its own if the record is gone, and a failed read must not stop a delete the
// operator may still approve. Every other bridged tool has nothing to add.
func (b *bridgedTool) DescribeForApproval(ctx context.Context, raw json.RawMessage) (string, error) {
	if b.policy.recipeSource != mcp.SourceRecipeCRM {
		return "", nil
	}
	target, ok := crmDeleteTargets[b.name]
	if !ok {
		return "", nil
	}
	var args struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &args); err != nil || strings.TrimSpace(args.ID) == "" {
		return "", nil
	}
	described := target.label + " · " + args.ID
	if name := b.crmRecordName(ctx, target, args.ID); name != "" {
		described = target.label + " «" + utf8cut.EllipsizeRunes(name, crmTargetNameRunes) + "» · " + args.ID
	}
	return described, nil
}

func (b *bridgedTool) crmRecordName(ctx context.Context, target crmDeleteTarget, id string) string {
	callCtx, cancel := context.WithTimeout(ctx, crmDescribeTimeout)
	defer cancel()
	payload, err := b.srv.CallTool(callCtx, target.showTool, map[string]any{"id": id})
	if err != nil {
		return ""
	}
	var shown struct {
		Data struct {
			Attributes map[string]any `json:"attributes"`
		} `json:"data"`
	}
	body := payload.Structured
	if len(body) == 0 {
		body = json.RawMessage(payload.Text)
	}
	if json.Unmarshal(body, &shown) != nil {
		return ""
	}
	name, _ := shown.Data.Attributes[target.nameField].(string)
	return strings.TrimSpace(name)
}
