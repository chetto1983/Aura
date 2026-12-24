package agui

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// cockpitFromOutside is a tap on a notification of the installed app, with the headers Chrome 159
// on Android sent (measured 2026-12-23): no session cookie, cross-site.
func cockpitFromOutside(t *testing.T, target string) *http.Request {
	t.Helper()
	request := navigation("/")
	parsed, err := url.ParseRequestURI(target)
	if err != nil {
		t.Fatal(err)
	}
	request.URL, request.RequestURI = parsed, target
	request.Header.Set("Sec-Fetch-Site", "cross-site")
	request.Header.Set("Sec-Fetch-Mode", "navigate")
	return request
}

func shellDeps() AuthDeps {
	deps := testDeps("operator-secret")
	deps.ShellRoute = func(*http.Request) bool { return true }
	return deps
}

// The browser withholds the Strict session cookie when something outside the browser opens the
// cockpit, so a signed-in person had to sign in at every tap on a notification.
func TestCockpitOpenedFromOutsideIsAskedAgainFromOurOrigin(t *testing.T) {
	for _, tc := range []struct{ target, escaped string }{
		{"/", "/"},
		{"/?settings=notifications&lang=it", "/?settings=notifications&amp;lang=it"},
		{"/c/0199-a?branch=2", "/c/0199-a?branch=2"},
		{"/documents", "/documents"},
		{"/mail/folder/f-1", "/mail/folder/f-1"},
		{"/mail/calendar?view=week&date=2026-12-24", "/mail/calendar?view=week&amp;date=2026-12-24"},
		{"/documents/library?q=a%20b&tags=x", "/documents/library?q=a%20b&amp;tags=x"},
		{`/c/a?b="><script>alert(1)</script>`, "/c/a?b=&#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			logs := captureRefusals(t)
			rec := refuse(t, shellDeps(), cockpitFromOutside(t, tc.target))
			if rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") != sessionChallenge {
				t.Fatalf("answer = %d %v, want the session 401", rec.Code, rec.Header())
			}
			if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
				t.Errorf("Content-Security-Policy = %q, want framing refused", csp)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", got)
			}
			body := rec.Body.String()
			if !strings.Contains(body, `<meta http-equiv="refresh" content="0;url=`+tc.escaped+`">`) || strings.Contains(body, "<script") {
				t.Errorf("the page does not ask for %s again: %s", tc.escaped, body)
			}
			if line := logs.String(); !strings.Contains(line, "reason=no_cookie") || !strings.Contains(line, "navigation=true") {
				t.Errorf("log = %q, want the refusal as before", line)
			}
		})
	}
}

func TestOnlyACrossSiteNavigationToACockpitPageIsAskedAgain(t *testing.T) {
	header := func(name string, values ...string) func(*http.Request) {
		return func(r *http.Request) { r.Header[name] = values }
	}
	const login = "/login?next=%2Fc%2Fabc"
	for _, tc := range []struct {
		name   string
		change func(*http.Request)
		want   string // the login page; empty for the plain 401
	}{
		// The refresh itself: the page can never answer its own request.
		{"the second request, with no session", header("Sec-Fetch-Site", "same-origin"), login},
		{"same-site", header("Sec-Fetch-Site", "same-site"), login},
		{"an address the person typed", header("Sec-Fetch-Site", "none"), login},
		{"no Sec-Fetch-Site", header("Sec-Fetch-Site"), login},
		{"two Sec-Fetch-Site", header("Sec-Fetch-Site", "cross-site", "cross-site"), login},
		{"a fetch", header("Sec-Fetch-Mode", "cors"), login},
		{"no Sec-Fetch-Mode", header("Sec-Fetch-Mode"), login},
		{"two Sec-Fetch-Mode", header("Sec-Fetch-Mode", "navigate", "navigate"), login},
		{"an XHR", header("Accept", "application/json"), ""},
		{"a POST", func(r *http.Request) { r.Method = http.MethodPost }, ""},
		{"a refused cookie", func(r *http.Request) { r.AddCookie(&http.Cookie{Name: testSessionCookie, Value: "forged"}) }, login},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := cockpitFromOutside(t, "/c/abc")
			tc.change(request)
			rec := refuse(t, shellDeps(), request)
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
	t.Run("a route the shell does not serve", func(t *testing.T) {
		deps := shellDeps()
		deps.ShellRoute = func(*http.Request) bool { return false }
		wantLoginRedirect(t, deps, cockpitFromOutside(t, "/c/abc"))
	})
	t.Run("no shell wired", func(t *testing.T) {
		wantLoginRedirect(t, testDeps("operator-secret"), cockpitFromOutside(t, "/c/abc"))
	})
}

// Only one plain root-relative path is asked again: what a browser could read as another site,
// or a page outside the cockpit, goes to the login page as before.
func TestCockpitPageNeverLeavesTheCockpit(t *testing.T) {
	for _, target := range []string{
		"//evil.example/c/abc",
		"//evil.example",
		`/\evil.example`,
		"/%5Cevil.example",
		"/%2Fevil.example",
		"/%2F%2Fevil.example/c/abc",
		"/c/%2F%2Fevil.example",
		"/c//evil.example",
		`/c/a\b`,
		`/c/a?b=\`,
		"/c/%5Cevil",
		"/c/a%0d%0aSet-Cookie:x=1",
		"/c/../api/me",
		"/c/%2e%2e/api/me",
		"/documents/../agent/run",
		"http://evil.example/c/abc",
		"https://evil.example/",
		"/api/me",
		"/agent/run",
		"/shared/abc",
		"/browser/abc",
		"/signing-in/abc",
		"/index.html",
		"/MailClient/",
		"/documentsx",
		"/mailbox",
		"/mail/../api/me",
		"/C/abc",
		"/c",
		"/c/",
		"/c/a/b",
		"/chat/abc",
	} {
		t.Run(target, func(t *testing.T) {
			wantLoginRedirect(t, shellDeps(), cockpitFromOutside(t, target))
		})
	}
	t.Run("a control character", func(t *testing.T) {
		request := cockpitFromOutside(t, "/c/abc")
		request.RequestURI = "/c/abc\r\nSet-Cookie: x=1"
		wantLoginRedirect(t, shellDeps(), request)
	})
}

func wantLoginRedirect(t *testing.T, deps AuthDeps, request *http.Request) {
	t.Helper()
	rec := refuse(t, deps, request)
	location := rec.Header().Get("Location")
	if rec.Code != http.StatusFound || (location != "/login" && !strings.HasPrefix(location, "/login?next=%2F")) {
		t.Fatalf("%s: answer = %d Location %q, want the login page", request.RequestURI, rec.Code, location)
	}
}
