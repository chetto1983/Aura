package mcptools

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// crmTargetNameRunes leaves room on the gateway's 120-rune line for the longest label ("trattativa"),
// a space and the quotes, and for the "…" of a cut name, which the gateway's NFKC spells "...".
const crmTargetNameRunes = 105

// unshownMarks are the characters the gateway drops from the line (its approvalStripped): a name of
// nothing else would leave empty quotes.
const unshownMarks = "<>&\"`"

// crmDescribeTimeout bounds the read the card waits on. A slower CRM gets a card that says the name
// was not readable.
const crmDescribeTimeout = 5 * time.Second

// DescribeForApproval names the record a CRM delete removes, for the operator asked to approve
// it (tools.ApprovalDescriber): "trattativa «Impianto fotovoltaico»", never the id, which the card
// then leaves out of the arguments too. The id is read as Execute sends it, by its exact key: a
// struct would also take "ID", and name a record other than the one deleted. The record is read
// with the same identity's session, through the matching show tool. When its name cannot be read
// the card names the kind and says so: the delete fails on its own if the record is gone, and a
// failed read must not stop a delete the operator may still approve. Every other bridged tool has
// nothing to add.
func (b *bridgedTool) DescribeForApproval(ctx context.Context, raw json.RawMessage) (string, error) {
	if b.policy.recipeSource != mcp.SourceRecipeCRM {
		return "", nil
	}
	target, ok := crmEntityDeletedBy(b.name)
	if !ok {
		return "", nil
	}
	var args map[string]any
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", nil
	}
	id, _ := args["id"].(string)
	if strings.TrimSpace(id) == "" {
		return "", nil
	}
	name := utf8cut.OneLine(b.crmRecordName(ctx, target, id))
	if strings.Trim(name, unshownMarks+" ") == "" {
		return target.Label + ", nome non leggibile", nil
	}
	return target.Label + " «" + utf8cut.EllipsizeRunes(name, crmTargetNameRunes) + "»", nil
}

func (b *bridgedTool) crmRecordName(ctx context.Context, target CRMEntity, id string) string {
	callCtx, cancel := context.WithTimeout(ctx, crmDescribeTimeout)
	defer cancel()
	payload, err := b.srv.CallTool(callCtx, target.Show, map[string]any{"id": id})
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
	name, _ := shown.Data.Attributes[target.NameField].(string)
	return name
}
