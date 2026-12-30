package mcptools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/mcp"
)

// crmMatchMaxRunes is Relaticle's bound on match.value (ResolvesUpsertMatch::MAX_MATCH_VALUE_LENGTH).
const crmMatchMaxRunes = 255

// CRMUpserter creates or updates a record through Relaticle's REST upsert, matched on the
// entity's unique field. The browser sends the value; the route and the field come from the table.
type CRMUpserter struct {
	rest crmREST
}

// NewCRMUpserter returns an upserter on the CRM at baseURL, signing in as the identity in ctx
// through server's grant, with the role admins gives it, as the MCP calls do (crm_role.go).
func NewCRMUpserter(baseURL, server string, tokens CRMTokens, admins Administrators) CRMUpserter {
	return CRMUpserter{rest: newCRMREST(baseURL, server, tokens, admins)}
}

// Upsert sends args, matched on value, to the entity's upsert route. Relaticle's answer comes back
// as it came for 2xx, 409, 422, 429 and 503; anything else is an error.
func (u CRMUpserter) Upsert(ctx context.Context, entity, value string, args map[string]any) (mcp.CRMAnswer, error) {
	e, ok := crmEntities[entity]
	if !ok || e.Upsert == "" {
		return mcp.CRMAnswer{}, mcp.ErrCRMNoRoute
	}
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > crmMatchMaxRunes {
		return mcp.CRMAnswer{}, fmt.Errorf("%w: match", mcp.ErrCRMBadArgument)
	}
	if err := crmCheckWrite(e, mcp.CRMCreate, args); err != nil {
		return mcp.CRMAnswer{}, err
	}
	body := make(map[string]any, len(args)+2)
	maps.Copy(body, args)
	body["match"] = map[string]string{"field": e.MatchField, "value": value}
	// A matched record keeps the emails and phones the file lacks, as in Relaticle's own import:
	// merge is aura.patch's, upstream's upsert replaces the list.
	body["merge"] = true
	payload, err := crmPayload(body)
	if err != nil {
		return mcp.CRMAnswer{}, fmt.Errorf("%w: %w", mcp.ErrCRMBadArgument, err)
	}
	return u.rest.call(ctx, http.MethodPost, e.Upsert, payload,
		http.StatusOK, http.StatusCreated, http.StatusConflict, http.StatusUnprocessableEntity,
		http.StatusTooManyRequests, http.StatusServiceUnavailable)
}

// crmPayload is body as JSON with `<`, `>` and `&` left as they are: json.Marshal writes each in six
// bytes, and the service's limit on a body is the one Aura's own route already held the row to.
func crmPayload(body map[string]any) ([]byte, error) {
	var payload bytes.Buffer
	encoder := json.NewEncoder(&payload)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(body)
	return bytes.TrimSuffix(payload.Bytes(), []byte("\n")), err
}
