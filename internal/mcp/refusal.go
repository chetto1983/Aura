package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"unicode/utf8"
)

// refusal.go keeps a remote server's own words when it refuses a call. go-sdk v1.9.0 surfaces a
// non-2xx body only when it holds a JSON-RPC error (mcp/streamable.go, checkResponse), and Google's
// Maps MCP answers a call without its key with a 403 whose body is a JSON-RPC RESULT, "Permission
// denied on the service." (measured 2026-12-13). The model saw `sending "tools/call": Forbidden`,
// and with nothing to go on it invented a configuration field. The transport records the body of
// a 401/403 into a slot the call's context carries (the SDK builds each POST with the context of
// Write), so concurrent calls never share one, and the bridge reads it back when the call fails.

// refusalPeekBytes bounds what is read of a refusal's body; the rest still reaches the SDK.
const refusalPeekBytes = 4096

// refusalTextRunes bounds the server's text quoted back to the model.
const refusalTextRunes = 300

// Refusal is the last 401/403 a watched call met, with the server's own text when it gave one.
type Refusal struct {
	Status int
	Text   string
}

type refusalSlot struct {
	mu      sync.Mutex
	refusal Refusal
	seen    bool
}

type refusalKey struct{}

// WatchRefusals returns a context whose remote requests record any 401/403 they meet, and a
// function reporting the last one. It is safe to call while the transport writes.
func WatchRefusals(ctx context.Context) (context.Context, func() (Refusal, bool)) {
	slot := &refusalSlot{}
	return context.WithValue(ctx, refusalKey{}, slot), func() (Refusal, bool) {
		slot.mu.Lock()
		defer slot.mu.Unlock()
		return slot.refusal, slot.seen
	}
}

// RefusalError says what the server answered and where its credential is set, wrapping err.
func RefusalError(err error, r Refusal) error {
	quoted := ""
	if r.Text != "" {
		quoted = `"` + r.Text + `" `
	}
	return fmt.Errorf("the server refused the call (HTTP %d): %sIts credentials are set by an operator in "+
		`Governance → Server MCP → "Modifica ambiente", as MCP_HEADER_<NAME> (an HTTP header) or `+
		"MCP_BEARER_TOKEN; Aura cannot change them. (%w)", r.Status, quoted, err)
}

type refusalRoundTripper struct{ base http.RoundTripper }

func (rt *refusalRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := rt.base.RoundTrip(req)
	if err != nil || (resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden) {
		return resp, err
	}
	slot, ok := req.Context().Value(refusalKey{}).(*refusalSlot)
	if !ok {
		return resp, nil
	}
	peek, _ := io.ReadAll(io.LimitReader(resp.Body, refusalPeekBytes))
	resp.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(peek), resp.Body), resp.Body}
	slot.mu.Lock()
	slot.refusal, slot.seen = Refusal{Status: resp.StatusCode, Text: refusalText(peek)}, true
	slot.mu.Unlock()
	return resp, nil
}

// withRefusalWatch wraps client's transport so a watched request records its refusal. It wraps
// rather than replaces the transport, so the hardened dialer survives.
func withRefusalWatch(base *http.Client) *http.Client {
	cloned := *base
	inner := cloned.Transport
	if inner == nil {
		inner = http.DefaultTransport
	}
	cloned.Transport = &refusalRoundTripper{base: inner}
	return &cloned
}

// refusalText is the server's own sentence: a JSON-RPC result's text content or error message,
// else the body as text. A body that is not UTF-8 yields nothing rather than garbage.
func refusalText(body []byte) string {
	body = bytes.TrimSpace(body)
	if len(body) == 0 || !utf8.Valid(body) {
		return ""
	}
	var message struct {
		Result *struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	text := string(body)
	if json.Unmarshal(body, &message) == nil {
		var parts []string
		if message.Result != nil {
			for _, c := range message.Result.Content {
				if c.Text != "" {
					parts = append(parts, c.Text)
				}
			}
		}
		if message.Error != nil && message.Error.Message != "" {
			parts = append(parts, message.Error.Message)
		}
		text = strings.Join(parts, " ")
	}
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > refusalTextRunes {
		text = string([]rune(text)[:refusalTextRunes])
	}
	return text
}
