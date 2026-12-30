package mcptools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/approvaltext"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	"github.com/chetto1983/aura/internal/utf8cut"
)

// crmTargetNameRunes leaves room on the gateway's 120-rune line for the longest label ("trattativa"),
// a space and the quotes, and for the "…" of a cut name, which the gateway's NFKC spells "...". When
// the record was added takes its room from the name.
const crmTargetNameRunes = 105

// crmAddedLayout writes when a record was added, to the second: two of one name can be added seconds
// apart. "aggiunta" agrees with every CRMEntity.Label.
const crmAddedLayout = ", aggiunta il 02/01/2006 alle 15:04:05"

// crmQuotes keeps the quotes of the card for the card: a name that closed them could go on as Aura's
// own words, with a date of its own.
var crmQuotes = strings.NewReplacer("«", "'", "»", "'")

// crmDescribeTimeout bounds the read the card waits on. A delete on a slower CRM is refused.
const crmDescribeTimeout = 5 * time.Second

var errCRMDeleteNoID = errors.New(`a CRM delete needs the id of the record, as text in the argument "id", so nobody was asked`)

// DescribeForApproval names the record a CRM delete removes, for the operator asked to approve
// it (tools.ApprovalDescriber): "azienda «Rossi Srl», aggiunta il 27/12/2026 alle 14:20:32", never the
// id, which the card then leaves out of the arguments too. The moment, on the clock of who reads the
// card, tells two records of one name apart. The id is read as Execute sends it, by its exact key: a
// struct would also take "ID", and name a record other than the one deleted. The record is read with
// the same identity's session, through the matching show tool. With no id to use, or when the record cannot be read, there
// is no card: it would ask for the delete of a record nobody can tell, so the call is refused and the
// model reads why, in Aura's words and none of the CRM's. A record that was read and has no name to
// show keeps its card, "trattativa senza nome". Every other bridged tool has nothing to add.
func (b *bridgedTool) DescribeForApproval(ctx context.Context, raw json.RawMessage) (string, error) {
	if b.policy.recipeSource != mcp.SourceRecipeCRM {
		return "", nil
	}
	target, ok := crmEntityDeletedBy(b.name)
	if !ok {
		return "", nil
	}
	var args map[string]any
	err := json.Unmarshal(raw, &args)
	id, _ := args["id"].(string)
	if err != nil || strings.TrimSpace(id) == "" {
		return "", errCRMDeleteNoID
	}
	name, added, err := b.crmRecord(ctx, target, id)
	if err != nil {
		slog.WarnContext(ctx, "crm record not read for its approval card; the delete is refused", "tool", b.name, "err", err)
		return "", fmt.Errorf("the record to delete could not be read from the CRM, so nobody was asked. "+
			"Check that it exists with %s and try again", NamespacedName(b.Spec().MCPServer, target.Show))
	}
	if name = approvaltext.LineText(name); name == "" {
		return target.Label + " senza nome" + added, nil
	}
	name = crmQuotes.Replace(name)
	return target.Label + " «" + utf8cut.EllipsizeRunes(name, crmTargetNameRunes-utf8.RuneCountInString(added)) + "»" + added, nil
}

// crmRecord reads the record's name, "" for one that has none, and when it was added, written in
// crmAddedLayout: "" when the answer gives no moment, or no zone is known to write it in. An answer
// without the name's attribute, or with one that is not text, is not a record it can vouch for: an
// error.
func (b *bridgedTool) crmRecord(ctx context.Context, target CRMEntity, id string) (name, added string, err error) {
	callCtx, cancel := context.WithTimeout(ctx, crmDescribeTimeout)
	defer cancel()
	payload, err := b.srv.CallTool(callCtx, target.Show, map[string]any{"id": id})
	if err != nil {
		return "", "", boundedMCPError(err)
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
		return "", "", fmt.Errorf("%s answered no JSON record: %w", target.Show, err)
	}
	value, has := shown.Data.Attributes[target.NameField]
	name, text := value.(string)
	if !has || (value != nil && !text) {
		return "", "", fmt.Errorf("%s answered a record with no %s to read", target.Show, target.NameField)
	}
	created, _ := shown.Data.Attributes["created_at"].(string)
	if at, err := time.Parse(time.RFC3339, created); err == nil && b.srv.zone != nil {
		added = at.In(b.srv.zone(ctx, identityctx.IdentityID(ctx))).Format(crmAddedLayout)
	}
	return name, added, nil
}
