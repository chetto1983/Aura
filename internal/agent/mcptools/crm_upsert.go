package mcptools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chetto1983/aura/internal/mcp"
)

// crmMatchMaxRunes is Relaticle's bound on match.value (ResolvesUpsertMatch::MAX_MATCH_VALUE_LENGTH).
const crmMatchMaxRunes = 255

// crmUpsertAnswerMaxBytes bounds what is read of Relaticle's answer: one record, or up to 25 ids.
const crmUpsertAnswerMaxBytes = 1 << 20

// CRMTokens gives the identity in ctx its bearer for an MCP resource server: the same grant its
// MCP session uses (mcp.StoredOAuthAccessToken), so the REST call cannot grow a second
// credential model.
type CRMTokens interface {
	AccessToken(ctx context.Context, server string) (string, error)
}

// CRMUpserter creates or updates a record through Relaticle's REST upsert, matched on the
// entity's unique field. The browser sends the value; the route and the field come from the table.
type CRMUpserter struct {
	baseURL string
	server  string
	tokens  CRMTokens
	admins  Administrators
	client  *http.Client
}

// NewCRMUpserter returns an upserter on the CRM at baseURL, signing in as the identity in ctx
// through server's grant, with the role admins gives it, as the MCP calls do (crm_role.go).
func NewCRMUpserter(baseURL, server string, tokens CRMTokens, admins Administrators) CRMUpserter {
	return CRMUpserter{
		baseURL: strings.TrimRight(baseURL, "/"),
		server:  server,
		tokens:  tokens,
		admins:  admins,
		client: &http.Client{
			Timeout: 30 * time.Second,
			// The sidecar is a fixed host: a redirect is not followed anywhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Upsert sends args, matched on value, to the entity's upsert route. Relaticle's answer comes back
// as it came for 2xx, 409, 422, 429 and 503; anything else is an error.
func (u CRMUpserter) Upsert(ctx context.Context, entity, value string, args map[string]any) (mcp.CRMUpsertAnswer, error) {
	e, ok := crmEntities[entity]
	if !ok || e.Upsert == "" {
		return mcp.CRMUpsertAnswer{}, mcp.ErrCRMNoRoute
	}
	value = strings.TrimSpace(value)
	if value == "" || utf8.RuneCountInString(value) > crmMatchMaxRunes {
		return mcp.CRMUpsertAnswer{}, fmt.Errorf("%w: match", mcp.ErrCRMBadArgument)
	}
	if err := crmCheckWrite(e, mcp.CRMCreate, args); err != nil {
		return mcp.CRMUpsertAnswer{}, err
	}
	if u.tokens == nil || u.baseURL == "" {
		return mcp.CRMUpsertAnswer{}, mcp.ErrCRMUnavailable
	}
	token, err := u.tokens.AccessToken(ctx, u.server)
	if err != nil {
		// No grant: the identity has no CRM, as for a missing mount on the MCP routes.
		return mcp.CRMUpsertAnswer{}, fmt.Errorf("%w: %w", mcp.ErrCRMUnavailable, err)
	}
	body := make(map[string]any, len(args)+2)
	maps.Copy(body, args)
	body["match"] = map[string]string{"field": e.MatchField, "value": value}
	// A matched record keeps the emails and phones the file lacks, as in Relaticle's own import:
	// merge is aura.patch's, upstream's upsert replaces the list.
	body["merge"] = true
	payload, err := json.Marshal(body)
	if err != nil {
		return mcp.CRMUpsertAnswer{}, fmt.Errorf("%w: %w", mcp.ErrCRMBadArgument, err)
	}
	return u.post(ctx, e.Upsert, token, payload)
}

func (u CRMUpserter) post(ctx context.Context, route, token string, payload []byte) (mcp.CRMUpsertAnswer, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.baseURL+"/api/v1/"+route, bytes.NewReader(payload))
	if err != nil {
		return mcp.CRMUpsertAnswer{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set(crmRoleHeader, crmRole(ctx, u.admins))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := u.client.Do(req) //nolint:gosec // G704: the CRM sidecar's fixed base URL.
	if err != nil {
		return mcp.CRMUpsertAnswer{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, crmUpsertAnswerMaxBytes+1))
	if err != nil {
		return mcp.CRMUpsertAnswer{}, err
	}
	if len(raw) > crmUpsertAnswerMaxBytes {
		return mcp.CRMUpsertAnswer{}, errors.New("crm upsert: answer over its bound")
	}
	switch resp.StatusCode {
	case http.StatusOK, http.StatusCreated, http.StatusConflict, http.StatusUnprocessableEntity,
		http.StatusTooManyRequests, http.StatusServiceUnavailable:
		if !json.Valid(raw) {
			return mcp.CRMUpsertAnswer{}, fmt.Errorf("crm upsert: %d without JSON", resp.StatusCode)
		}
		return mcp.CRMUpsertAnswer{Status: resp.StatusCode, Body: raw, RetryAfter: resp.Header.Get("Retry-After")}, nil
	}
	return mcp.CRMUpsertAnswer{}, fmt.Errorf("crm upsert: status %d", resp.StatusCode)
}
