package pimprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// goferSecretHeader carries AURA_GOFER_ADMIN_SECRET to Gofer's instance routes.
const goferSecretHeader = "X-Gofer-Admin-Secret" // #nosec G101 -- a header name, not a credential.

// GoferApps calls Gofer's instance routes. It hands the admin-set provider apps to Gofer, which
// takes over the PIM's mail and redeems the grants the PIM holds with the same clients (spec
// 2026-12-02-gofer-replaces-pim, section 8); Gofer stores each app sealed and uses it from the
// next sign-in on. It also removes a removed identity's Gofer user (gofer_users.go).
type GoferApps struct {
	base       string
	secret     string
	client     *http.Client
	firstPause time.Duration
	attempts   int
}

// NewGoferApps returns nil when secret is empty: Gofer's instance routes are off without one.
// base is Gofer's web root, e.g. http://aura-gofer:8090/MailClient.
func NewGoferApps(base, secret string) *GoferApps {
	if strings.TrimSpace(secret) == "" {
		return nil
	}
	return &GoferApps{
		base:       strings.TrimRight(base, "/"),
		secret:     secret,
		client:     &http.Client{Timeout: 15 * time.Second},
		firstPause: 2 * time.Second,
		attempts:   12,
	}
}

// Push PUTs one app to Gofer. An error never quotes the secret or the app's.
func (g *GoferApps) Push(ctx context.Context, app App) error {
	body, err := json.Marshal(map[string]string{
		"client_id":     app.ClientID,
		"client_secret": app.ClientSecret,
		"tenant":        app.Tenant(),
	})
	if err != nil {
		return err
	}
	status, err := g.call(ctx, http.MethodPut, "/instance/providers/"+url.PathEscape(app.Provider), body)
	if err != nil {
		return fmt.Errorf("pimprovider: hand the %s app to Gofer: %w", app.Provider, err)
	}
	if status != http.StatusNoContent {
		return fmt.Errorf("pimprovider: Gofer answered %d to the %s app", status, app.Provider)
	}
	return nil
}

// call sends one request to Gofer's instance route at path, with the secret, and returns the
// status. The answer's body is drained and dropped: the status is the contract.
func (g *GoferApps) call(ctx context.Context, method, path string, body []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, g.base+path, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set(goferSecretHeader, g.secret)
	resp, err := g.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	return resp.StatusCode, nil
}

type appReader interface {
	Get(ctx context.Context, provider string) (App, error)
}

// PushAll hands Gofer every configured app, once at boot. aura-gofer starts only after aura
// (compose's depends_on), so the first attempts can find nothing listening: a failed provider
// is retried with a doubling pause, a bounded number of times, until ctx ends at shutdown.
func (g *GoferApps) PushAll(ctx context.Context, apps appReader) {
	pending := ManagedProviders()
	pause := g.firstPause
	for attempt := 1; ; attempt++ {
		var failed []string
		var lastErr error
		for _, provider := range pending {
			app, err := apps.Get(ctx, provider)
			if errors.Is(err, ErrNotConfigured) {
				continue
			}
			if err == nil {
				err = g.Push(ctx, app)
			}
			if err != nil {
				failed, lastErr = append(failed, provider), err
			}
		}
		if len(failed) == 0 || ctx.Err() != nil {
			return
		}
		if attempt == g.attempts {
			slog.Error("pim providers: Gofer did not take the provider apps; saving one again retries", "providers", failed, "err", lastErr)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pending, pause = failed, min(2*pause, time.Minute)
	}
}
