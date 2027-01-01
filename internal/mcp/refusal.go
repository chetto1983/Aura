package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

// A 413 is kept for another reason: the server did not take the request, so a call that had sent nothing
// before it did nothing at all, which the SDK's bare "Request Entity Too Large" does not tell.

// Refusal is the last 401, 403 or 413 a watched call met, with the server's own text when it gave one.
type Refusal struct {
	Status int
	Text   string
	// Unread marks a 413 in a call no request of which was taken.
	Unread bool
}

type refusalSlot struct {
	mu      sync.Mutex
	refusal Refusal
	seen    bool
	// taken is set once a request of the call may have been acted on: answered with anything but a
	// refusal, or lost on its way.
	taken bool
}

type refusalKey struct{}

// WatchRefusals returns a context whose remote requests record any 401, 403 or 413 they meet, and a
// function reporting the last one. It is safe to call while the transport writes.
func WatchRefusals(ctx context.Context) (context.Context, func() (Refusal, bool)) {
	slot := &refusalSlot{}
	return context.WithValue(ctx, refusalKey{}, slot), func() (Refusal, bool) {
		slot.mu.Lock()
		defer slot.mu.Unlock()
		refusal := slot.refusal
		refusal.Unread = refusal.Status == http.StatusRequestEntityTooLarge && !slot.taken
		return refusal, slot.seen
	}
}

// WithoutRefusalWatch keeps a session's own requests out of the slot of the call they happen
// inside: a session opened there (the SDK detaches the context of Connect but keeps its values for
// the standalone GET, its reconnects, the closing DELETE) and the reading of its tools, there or
// after a redial.
// Their answers are no call's refusal, and a 200 among them would erase the one the call met.
func WithoutRefusalWatch(ctx context.Context) context.Context {
	return context.WithValue(ctx, refusalKey{}, (*refusalSlot)(nil))
}

// RefusalError says what the server answered, wrapping err. For a request too large, that nothing was
// sent, when that is known, and err itself when it is not: a server that asked a form half way is called
// again with the answer. For any other, where its credential is set. An
// identity that has not signed in to an OAuth server is not an operator's credential: its error
// already names `aura mcp login`, and a static token set by the operator would replace every
// identity's own sign-in.
func RefusalError(server string, err error, r Refusal) error {
	if errors.Is(err, ErrOAuthAuthorizationRequired) || r.Status == http.StatusRequestEntityTooLarge && !r.Unread {
		return err
	}
	if r.Unread {
		return NotSent(fmt.Errorf("nothing was sent: the server takes no request this large, so give it a smaller file or less text (%w)", err))
	}
	quoted := ""
	if r.Text != "" {
		quoted = `"` + r.Text + `" `
	}
	return fmt.Errorf("the server refused the call (HTTP %d): %sIts credential is set by an operator in "+
		`Strumenti → Connettori → %q → "Dettagli tecnici" → "Modifica ambiente", as an HTTP header or a Bearer token; `+
		"Aura cannot change it. (%w)", r.Status, quoted, server, err)
}

type refusalRoundTripper struct{ base http.RoundTripper }

func (rt *refusalRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := rt.base.RoundTrip(req)
	slot, _ := req.Context().Value(refusalKey{}).(*refusalSlot)
	if slot == nil {
		return resp, err
	}
	if err != nil {
		slot.mu.Lock()
		slot.taken = true
		slot.mu.Unlock()
		return resp, err
	}
	// A later answer (the retry after authorization, a busy retry) is the call's last word.
	refusal, seen := Refusal{}, false
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusRequestEntityTooLarge:
		peek, _ := io.ReadAll(io.LimitReader(resp.Body, refusalPeekBytes))
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(peek), resp.Body), resp.Body}
		refusal, seen = Refusal{Status: resp.StatusCode, Text: refusalText(peek)}, true
	}
	slot.mu.Lock()
	slot.taken = slot.taken || !seen
	slot.refusal, slot.seen = refusal, seen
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
// else the body as text. A body that is not UTF-8 yields nothing rather than garbage; one the peek
// cut inside a rune loses only that rune.
func refusalText(body []byte) string {
	body = bytes.TrimSpace(trimPartialRune(body))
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
		if len(parts) > 0 {
			text = strings.Join(parts, " ")
		}
	}
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > refusalTextRunes {
		text = string([]rune(text)[:refusalTextRunes])
	}
	return text
}

// trimPartialRune drops an incomplete UTF-8 sequence at the end of body, at most utf8.UTFMax-1
// bytes, so a peek cut inside a rune keeps the text before it.
func trimPartialRune(body []byte) []byte {
	for cut := 1; cut < utf8.UTFMax && cut <= len(body); cut++ {
		if utf8.RuneStart(body[len(body)-cut]) {
			if !utf8.FullRune(body[len(body)-cut:]) {
				return body[:len(body)-cut]
			}
			break
		}
	}
	return body
}
