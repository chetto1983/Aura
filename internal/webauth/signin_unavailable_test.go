package webauth

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	authulamodels "github.com/Authula/authula/models"
	"github.com/Authula/authula/plugins/email-password/constants"
)

const (
	testSignInPath   = "/auth/email-password/sign-in"
	unavailableBody  = `{"message":"sign-in unavailable"}`
	pgxConnectFailed = "failed to connect to `user=aura_app database=aura`: 10.0.0.7:5432: connection refused"
)

func TestSignInUnavailableReplacesWhatIsNotAWrongCredential(t *testing.T) {
	wrapped := "failed to connect: password authentication failed: " + constants.ErrInvalidCredentials.Error()
	cases := map[string]struct {
		body   string
		logged string
	}{
		"a database error":                           {`{"message":"` + pgxConnectFailed + `"}`, pgxConnectFailed},
		"an error that quotes the credential answer": {`{"message":"` + wrapped + `"}`, wrapped},
		"a body that is not JSON":                    {"dial tcp: connection refused", "dial tcp: connection refused"},
		"the credential answer without its JSON":     {constants.ErrInvalidCredentials.Error(), constants.ErrInvalidCredentials.Error()},
		"a message that is not a string":             {`{"message":5}`, `{\"message\":5}`},
		"a JSON array":                               {"[]", "[]"},
		"a JSON null":                                {"null", "null"},
		"an empty body":                              {"", `answer=""`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			logged := captureSlog(t)
			reqCtx := signInContext(http.MethodPost, testSignInPath, http.StatusUnauthorized, tc.body)

			completeSignIn(t, reqCtx)

			if reqCtx.ResponseStatus != http.StatusServiceUnavailable || string(reqCtx.ResponseBody) != unavailableBody {
				t.Errorf("answered %d %s, want 503 %s", reqCtx.ResponseStatus, reqCtx.ResponseBody, unavailableBody)
			}
			if got := reqCtx.ResponseHeaders.Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
			if !strings.Contains(logged.String(), tc.logged) || strings.Count(logged.String(), "\n") != 1 {
				t.Errorf("log = %q, want one line with %q", logged.String(), tc.logged)
			}
		})
	}
}

func TestSignInUnavailableLeavesEveryOtherAnswerAlone(t *testing.T) {
	invalid := `{"message":"` + constants.ErrInvalidCredentials.Error() + `"}`
	databaseError := `{"message":"` + pgxConnectFailed + `"}`
	cases := map[string]struct {
		method, path string
		status       int
		body         string
	}{
		"wrong credentials":             {http.MethodPost, testSignInPath, http.StatusUnauthorized, invalid},
		"the two-factor redirect":       {http.MethodPost, testSignInPath, http.StatusOK, `{"totp_redirect":true}`},
		"a refused CSRF pair":           {http.MethodPost, testSignInPath, http.StatusForbidden, `{"message":"invalid csrf token"}`},
		"an unreadable request":         {http.MethodPost, testSignInPath, http.StatusUnprocessableEntity, `{"message":"EOF"}`},
		"the rate limit":                {http.MethodPost, testSignInPath, http.StatusTooManyRequests, `{"message":"rate limit exceeded"}`},
		"the two-factor step's own 503": {http.MethodPost, testSignInPath, http.StatusServiceUnavailable, `{"message":"totp verification unavailable"}`},
		"a wrong two-factor code":       {http.MethodPost, "/auth/totp/verify", http.StatusUnauthorized, `{"message":"invalid totp code"}`},
		"a missing session":             {http.MethodGet, "/auth/me", http.StatusUnauthorized, `{"message":"Unauthorized"}`},
		"another method on the route":   {http.MethodGet, testSignInPath, http.StatusUnauthorized, databaseError},
		"a longer path":                 {http.MethodPost, testSignInPath + "/more", http.StatusUnauthorized, databaseError},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			logged := captureSlog(t)
			reqCtx := signInContext(tc.method, tc.path, tc.status, tc.body)
			reqCtx.ResponseHeaders.Set("X-Kept", "yes")

			completeSignIn(t, reqCtx)

			if reqCtx.ResponseStatus != tc.status || string(reqCtx.ResponseBody) != tc.body || reqCtx.ResponseHeaders.Get("X-Kept") != "yes" {
				t.Errorf("answered %d %s %v, want %d %s unchanged", reqCtx.ResponseStatus, reqCtx.ResponseBody, reqCtx.ResponseHeaders, tc.status, tc.body)
			}
			if logged.Len() != 0 {
				t.Errorf("logged %q, want nothing", logged.String())
			}
		})
	}
}

func signInContext(method, path string, status int, body string) *authulamodels.RequestContext {
	reqCtx := &authulamodels.RequestContext{
		Request: httptest.NewRequest(method, path, nil),
		Method:  method,
		Path:    path,
		Values:  map[string]any{},
	}
	reqCtx.SetResponse(status, http.Header{"Content-Type": {"application/json"}}, []byte(body))
	return reqCtx
}

// completeSignIn runs the hook as Authula's router does: the matcher first, then the handler.
func completeSignIn(t *testing.T, reqCtx *authulamodels.RequestContext) {
	t.Helper()
	hook := signInUnavailableHook()
	if hook.Stage != authulamodels.HookOnComplete || hook.PluginID != "" || hook.Async {
		t.Fatalf("hook = stage %v, plugin %q, async %t; want a synchronous HookOnComplete on every route", hook.Stage, hook.PluginID, hook.Async)
	}
	if !hook.Matcher(reqCtx) {
		return
	}
	if err := hook.Handler(reqCtx); err != nil {
		t.Fatalf("hook: %v", err)
	}
}

func captureSlog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logged
}
