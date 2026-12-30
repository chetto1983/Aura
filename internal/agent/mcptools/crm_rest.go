package mcptools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/chetto1983/aura/internal/mcp"
)

// crmAnswerMaxBytes bounds what is read of the CRM's REST answer: one record, up to 25 ids, or a field's
// options. A record has formatted texts of 200 KB, each up to six times that in JSON, and it may have
// several.
const crmAnswerMaxBytes = 16 << 20

// CRMTokens gives the identity in ctx its bearer for an MCP resource server: the same grant its
// MCP session uses (mcp.StoredOAuthAccessToken), so the REST calls cannot grow a second
// credential model.
type CRMTokens interface {
	AccessToken(ctx context.Context, server string) (string, error)
}

// crmREST calls Relaticle's REST routes beside its MCP route, as the identity in ctx: the same
// grant, and the same role header as its MCP calls (crm_role.go), since both pass one guard.
type crmREST struct {
	baseURL string
	server  string
	tokens  CRMTokens
	admins  Administrators
	client  *http.Client
}

func newCRMREST(baseURL, server string, tokens CRMTokens, admins Administrators) crmREST {
	return crmREST{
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

// call sends payload (nil for none) to /api/v1/<route> and keeps Relaticle's answer as it came
// when its status is one of expected and its body is JSON; any other answer is an error.
func (c crmREST) call(ctx context.Context, method, route string, payload []byte, expected ...int) (mcp.CRMAnswer, error) {
	if c.tokens == nil || c.baseURL == "" {
		return mcp.CRMAnswer{}, mcp.ErrCRMUnavailable
	}
	token, err := c.tokens.AccessToken(ctx, c.server)
	if err != nil {
		// No grant: the identity has no CRM, as for a missing mount on the MCP routes.
		return mcp.CRMAnswer{}, fmt.Errorf("%w: %w", mcp.ErrCRMUnavailable, err)
	}
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+"/api/v1/"+route, body)
	if err != nil {
		return mcp.CRMAnswer{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set(crmRoleHeader, crmRole(ctx, c.admins))
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req) //nolint:gosec // G704: the CRM sidecar's fixed base URL.
	if err != nil {
		return mcp.CRMAnswer{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, crmAnswerMaxBytes+1))
	if err != nil {
		return mcp.CRMAnswer{}, err
	}
	if len(raw) > crmAnswerMaxBytes {
		return mcp.CRMAnswer{}, fmt.Errorf("crm %s: answer over its bound", route)
	}
	// The service refuses a body over its limit in plain text, before any route.
	if resp.StatusCode == http.StatusRequestEntityTooLarge {
		return mcp.CRMAnswer{}, fmt.Errorf("%w: crm %s", mcp.ErrCRMTooLong, route)
	}
	if !slices.Contains(expected, resp.StatusCode) {
		return mcp.CRMAnswer{}, fmt.Errorf("crm %s: status %d", route, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusNoContent && !json.Valid(raw) {
		return mcp.CRMAnswer{}, fmt.Errorf("crm %s: %d without JSON", route, resp.StatusCode)
	}
	return mcp.CRMAnswer{Status: resp.StatusCode, Body: raw, RetryAfter: resp.Header.Get("Retry-After")}, nil
}
