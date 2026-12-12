package agui

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// captureRefusals routes the default logger into a buffer at debug, so a test can read
// which refusals were logged and at what level.
func captureRefusals(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// The refusal reason is what an appliance's log needs to say why someone was sent back to
// the login page: before 2026-10-04 it said nothing, and an iPad report could not tell a
// cookie the browser never sent from one the server refused.
func TestRequireAuthLogsWhySessionWasRefused(t *testing.T) {
	deps := testDeps("operator-secret")
	stale := httptest.NewRequest(http.MethodGet, "/chat/abc", nil)
	stale.Header.Set("Accept", "text/html")
	stale.AddCookie(&http.Cookie{Name: testSessionCookie, Value: "forged"})
	for _, tc := range []struct {
		name  string
		req   *http.Request
		want  string
		level string
	}{
		{"navigation without a cookie", navigation("/chat/abc"), "reason=no_cookie", "level=INFO"},
		{"api call without a cookie", httptest.NewRequest(http.MethodGet, "/api/me", nil), "reason=no_cookie", "level=DEBUG"},
		{"navigation with a refused cookie", stale, "reason=session_refused", "level=INFO"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := captureRefusals(t)
			next, hit := nextRecorder()
			RequireAuth(next, deps).ServeHTTP(httptest.NewRecorder(), tc.req)
			if *hit {
				t.Fatal("next was reached without a session")
			}
			line := logs.String()
			for _, want := range []string{`msg="web session refused"`, tc.want, tc.level, "path=" + tc.req.URL.Path} {
				if !strings.Contains(line, want) {
					t.Errorf("log %q is missing %q", line, want)
				}
			}
		})
	}
}

func TestRequireAuthLogsAnIdentityThatIsGone(t *testing.T) {
	deps := testDeps("operator-secret")
	deps.Identities = &fakeIdentities{known: map[string]Identity{}}
	logs := captureRefusals(t)
	next, _ := nextRecorder()
	RequireAuth(next, deps).ServeHTTP(httptest.NewRecorder(), validCookieReq(deps, "/", true))
	if !strings.Contains(logs.String(), "reason=identity_gone") {
		t.Fatalf("log %q does not name the gone identity", logs.String())
	}
}

// The provider's cookie name decides "no cookie" versus "refused": another cookie, such as a
// stale one from the retired passphrase login, is not Authula's, and reading the wrong name
// would call every refused Authula session a missing cookie.
func TestMissingOrRefusedReadsTheProvidersCookie(t *testing.T) {
	deps := AuthDeps{SessionCookieName: "__Host-authula_session"}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-aura_session", Value: "passphrase-cookie"})
	if got := deps.missingOrRefused(req); got != refusedNoCookie {
		t.Fatalf("passphrase cookie under Authula = %q, want %q", got, refusedNoCookie)
	}
	req.AddCookie(&http.Cookie{Name: "__Host-authula_session", Value: "x"})
	if got := deps.missingOrRefused(req); got != refusedSession {
		t.Fatalf("Authula cookie = %q, want %q", got, refusedSession)
	}
}

func TestRequireAuthTruncatesTheLoggedUserAgent(t *testing.T) {
	logs := captureRefusals(t)
	req := navigation("/chat/abc")
	req.Header.Set("User-Agent", strings.Repeat("a", 4*userAgentLogCap))
	next, _ := nextRecorder()
	RequireAuth(next, testDeps("operator-secret")).ServeHTTP(httptest.NewRecorder(), req)
	if strings.Contains(logs.String(), strings.Repeat("a", userAgentLogCap+1)) {
		t.Fatal("the logged user agent is not capped")
	}
	if !strings.Contains(logs.String(), strings.Repeat("a", userAgentLogCap)) {
		t.Fatal("the logged user agent lost its first bytes")
	}
}

// A refused navigation used to land on a bare /login, so signing in again dropped the
// person on the home page whatever they had open.
func TestRefusedNavigationKeepsItsPage(t *testing.T) {
	for _, tc := range []struct{ path, want string }{
		{"/", "/login"},
		{"/chat/abc?branch=2", "/login?next=%2Fchat%2Fabc%3Fbranch%3D2"},
		{"/api/assets/a1/download", "/login"},
	} {
		rec := httptest.NewRecorder()
		next, _ := nextRecorder()
		RequireAuth(next, testDeps("operator-secret")).ServeHTTP(rec, navigation(tc.path))
		if rec.Code != http.StatusFound {
			t.Fatalf("%s: status = %d, want 302", tc.path, rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != tc.want {
			t.Errorf("%s: Location = %q, want %q", tc.path, loc, tc.want)
		}
	}
}

func navigation(target string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("Accept", "text/html")
	return req
}

// Behind Caddy's forward_auth the refused request is the identity check, not the page: the
// page is in X-Forwarded-Uri, and only a plain path inside the mail client is kept.
func TestRefusedMailClientNavigationReturnsToTheMailClient(t *testing.T) {
	for _, tc := range []struct {
		forwarded []string
		want      string
	}{
		{[]string{"/MailClient/"}, "/login?next=%2FMailClient%2F"},
		{[]string{"/MailClient/email/42?folder=inbox"}, "/login?next=%2FMailClient%2Femail%2F42%3Ffolder%3Dinbox"},
		{[]string{"//evil.example/MailClient/"}, "/login"},
		{[]string{`/\evil.example/MailClient/`}, "/login"},
		{[]string{"/MailClient/../api/me"}, "/login"},
		{[]string{"/MailClient/%2e%2e/api/me"}, "/login"},
		{[]string{"/MailClient//evil.example"}, "/login"},
		{[]string{`/MailClient/a\b`}, "/login"},
		{[]string{"/MailClient/%5Cevil"}, "/login"},
		{[]string{"/MailClient/\r\nSet-Cookie: x=1"}, "/login"},
		{[]string{"https://evil.example/MailClient/"}, "/login"},
		{[]string{"/MailClientX/"}, "/login"},
		{[]string{"/chat/abc"}, "/login"},
		{[]string{""}, "/login"},
		{nil, "/login"},
		{[]string{"/MailClient/", "/MailClient/email/1"}, "/login"},
	} {
		request := navigation(MailEdgeIdentityPath)
		for _, value := range tc.forwarded {
			request.Header.Add("X-Forwarded-Uri", value)
		}
		rec := httptest.NewRecorder()
		next, _ := nextRecorder()
		RequireAuth(next, testDeps("operator-secret")).ServeHTTP(rec, request)
		if loc := rec.Header().Get("Location"); rec.Code != http.StatusFound || loc != tc.want {
			t.Errorf("X-Forwarded-Uri %q: %d Location %q, want %q", tc.forwarded, rec.Code, loc, tc.want)
		}
	}
	// Elsewhere the header means nothing: the page is the request's own.
	request := navigation("/chat/abc")
	request.Header.Set("X-Forwarded-Uri", "/MailClient/")
	rec := httptest.NewRecorder()
	next, _ := nextRecorder()
	RequireAuth(next, testDeps("operator-secret")).ServeHTTP(rec, request)
	if loc := rec.Header().Get("Location"); loc != "/login?next=%2Fchat%2Fabc" {
		t.Errorf("a cockpit page with X-Forwarded-Uri: Location %q", loc)
	}
}

const consentReturn = mailConsentCallbackPath + "?state=secret-state&code=secret-code&scope=a+b"

// consentReturnRequest is forward_auth's question about Google's return, with the headers
// Chromium 153 and WebKit 26.5 sent (measured 2026-12-12): no session cookie, cross-site.
func consentReturnRequest() *http.Request {
	request := navigation(MailEdgeIdentityPath)
	request.Header.Set("X-Forwarded-Method", http.MethodGet)
	request.Header.Set("X-Forwarded-Uri", consentReturn)
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	request.Header.Set("Sec-Fetch-Mode", "navigate")
	return request
}

func refuse(t *testing.T, deps AuthDeps, request *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	next, hit := nextRecorder()
	RequireAuth(next, deps).ServeHTTP(rec, request)
	if *hit {
		t.Fatal("next was reached without a session")
	}
	return rec
}

// The browser withholds the Strict session cookie from Google's return, so a signed-in person
// looked signed out and lost the consent at the login page. The page asks again from our origin.
func TestMailConsentReturnIsAskedAgainFromOurOrigin(t *testing.T) {
	logs := captureRefusals(t)
	rec := refuse(t, testDeps("operator-secret"), consentReturnRequest())
	// forward_auth lets any 2xx through to Gofer, which would get no identity.
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	for name, want := range map[string]string{
		"Content-Type":            "text/html; charset=utf-8",
		"Cache-Control":           "no-store",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'",
		"WWW-Authenticate":        sessionChallenge,
		"Location":                "",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	escaped := mailConsentCallbackPath + "?state=secret-state&amp;code=secret-code&amp;scope=a+b"
	for _, want := range []string{`<meta http-equiv="refresh" content="0;url=` + escaped + `">`, `href="` + escaped + `"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("the page does not carry %s: %s", want, rec.Body)
		}
	}
	if line := logs.String(); !strings.Contains(line, "reason=no_cookie") || strings.Contains(line, "secret-") {
		t.Errorf("log = %q, want the reason and neither code nor state", line)
	}
}

func TestOnlyTheMailConsentReturnIsAskedAgain(t *testing.T) {
	forwarded := func(uri string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("X-Forwarded-Uri", uri) }
	}
	header := func(name string, values ...string) func(*http.Request) {
		return func(r *http.Request) { r.Header[name] = values }
	}
	const login = "/login?next=%2FMailClient%2Fauth%2Fgoogle%2Fmailbox%2Fcallback%3Fstate%3Dsecret-state%26code%3Dsecret-code%26scope%3Da%2Bb"
	for _, tc := range []struct {
		name   string
		change func(*http.Request)
		want   string // the login page; empty for the plain 401
	}{
		{"the second request, with no session", header("Sec-Fetch-Site", "same-origin"), login},
		{"same-site", header("Sec-Fetch-Site", "same-site"), login},
		{"no Sec-Fetch-Site", header("Sec-Fetch-Site"), login},
		{"two Sec-Fetch-Site", header("Sec-Fetch-Site", "cross-site", "cross-site"), login},
		{"a fetch", header("Sec-Fetch-Mode", "cors"), login},
		{"no Sec-Fetch-Mode", header("Sec-Fetch-Mode"), login},
		{"a POST", header("X-Forwarded-Method", http.MethodPost), login},
		{"no method", header("X-Forwarded-Method"), login},
		{"an XHR", header("Accept", "application/json"), ""},
		{"a refused cookie", func(r *http.Request) { r.AddCookie(&http.Cookie{Name: testSessionCookie, Value: "forged"}) }, login},
		{"another page", forwarded("/MailClient/email/1"), "/login?next=%2FMailClient%2Femail%2F1"},
		{"a suffix", forwarded(mailConsentCallbackPath + "/x"), "/login?next=%2FMailClient%2Fauth%2Fgoogle%2Fmailbox%2Fcallback%2Fx"},
		{"a trailing slash", forwarded(mailConsentCallbackPath + "/"), "/login?next=%2FMailClient%2Fauth%2Fgoogle%2Fmailbox%2Fcallback%2F"},
		{"an encoded path", forwarded("/MailClient/auth/google/mailbox/%63allback"), "/login?next=%2FMailClient%2Fauth%2Fgoogle%2Fmailbox%2F%2563allback"},
		{"another host", forwarded("//evil.example" + mailConsentCallbackPath), "/login"},
		{"a backslash", forwarded(mailConsentCallbackPath + `?a=\`), "/login"},
		{"two pages", header("X-Forwarded-Uri", consentReturn, consentReturn), "/login"},
		{"another endpoint", func(r *http.Request) { r.URL.Path = "/api/me" }, "/login"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := consentReturnRequest()
			tc.change(request)
			rec := refuse(t, testDeps("operator-secret"), request)
			if tc.want == "" {
				if rec.Code != http.StatusUnauthorized || rec.Body.String() != "unauthorized\n" {
					t.Fatalf("answer = %d %q, want the plain 401", rec.Code, rec.Body)
				}
				return
			}
			if got := rec.Header().Get("Location"); rec.Code != http.StatusFound || got != tc.want {
				t.Fatalf("answer = %d Location %q, want 302 %q", rec.Code, got, tc.want)
			}
		})
	}
	t.Run("an identity that is gone", func(t *testing.T) {
		deps := testDeps("operator-secret")
		deps.Identities = &fakeIdentities{known: map[string]Identity{}}
		request := consentReturnRequest()
		for _, cookie := range validCookieReq(deps, "/", true).Cookies() {
			request.AddCookie(cookie)
		}
		if rec := refuse(t, deps, request); rec.Code != http.StatusFound || rec.Header().Get("Location") != login {
			t.Fatalf("answer = %d Location %q", rec.Code, rec.Header().Get("Location"))
		}
	})
}

func TestMailConsentReturnCannotLeaveItsAttribute(t *testing.T) {
	request := consentReturnRequest()
	request.Header.Set("X-Forwarded-Uri", mailConsentCallbackPath+`?a="><script>alert(1)</script>&b='//evil.example`)
	rec := refuse(t, testDeps("operator-secret"), request)
	escaped := mailConsentCallbackPath + `?a=&#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;&amp;b=&#39;//evil.example`
	body := rec.Body.String()
	if rec.Code != http.StatusUnauthorized || strings.Count(body, escaped) != 3 || strings.Contains(body, "<script") {
		t.Fatalf("answer = %d %s", rec.Code, body)
	}
}
