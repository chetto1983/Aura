package mcptools

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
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

// crmDescribeTimeout bounds the read the card waits on. A delete on a slower CRM is refused.
const crmDescribeTimeout = 5 * time.Second

// DescribeForApproval names the record a CRM delete removes, for the operator asked to approve
// it (tools.ApprovalDescriber): "trattativa «Impianto fotovoltaico»", never the id, which the card
// then leaves out of the arguments too. The id is read as Execute sends it, by its exact key: a
// struct would also take "ID", and name a record other than the one deleted. The record is read
// with the same identity's session, through the matching show tool. When it cannot be read there is
// no card: with no name and no id it would ask for the delete of a record nobody can tell, so the
// call is refused and the model reads why, in Aura's words and none of the CRM's. A record that was
// read and has no name to show keeps its card, "trattativa senza nome". Every other bridged tool has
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
	read, err := b.crmRecordName(ctx, target, id)
	if err != nil {
		slog.WarnContext(ctx, "crm record not read for its approval card; the delete is refused", "tool", b.name, "err", err)
		return "", fmt.Errorf("the record to delete could not be read from the CRM, so nobody was asked. "+
			"Check that it exists with %s and try again", NamespacedName(b.Spec().MCPServer, target.Show))
	}
	name := utf8cut.OneLine(read)
	if strings.Trim(name, unshownMarks+" ") == "" {
		return target.Label + " senza nome", nil
	}
	return target.Label + " «" + utf8cut.EllipsizeRunes(name, crmTargetNameRunes) + "»", nil
}

// crmRecordName reads the record's name, "" for one that has none. An answer without the name's
// attribute, or with one that is not text, is not a record it can vouch for: an error.
func (b *bridgedTool) crmRecordName(ctx context.Context, target CRMEntity, id string) (string, error) {
	callCtx, cancel := context.WithTimeout(ctx, crmDescribeTimeout)
	defer cancel()
	payload, err := b.srv.CallTool(callCtx, target.Show, map[string]any{"id": id})
	if err != nil {
		return "", boundedMCPError(err)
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
	if err := json.Unmarshal(body, &shown); err != nil {
		return "", fmt.Errorf("%s answered no JSON record: %w", target.Show, err)
	}
	value, has := shown.Data.Attributes[target.NameField]
	name, text := value.(string)
	if !has || (value != nil && !text) {
		return "", fmt.Errorf("%s answered a record with no %s to read", target.Show, target.NameField)
	}
	return name, nil
}
