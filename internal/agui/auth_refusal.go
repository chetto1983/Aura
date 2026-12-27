package agui

import (
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode"
)

// Why a request was sent to the login page instead of the cockpit. Until 2026-10-04 the gate
// said nothing: a member reported being asked to sign in again after opening a PDF on an
// iPad, and their appliance's log could not tell a cookie the browser never sent from one
// the server refused (prd.md §3).
const (
	refusedNoCookie     = "no_cookie"
	refusedSession      = "session_refused"
	refusedIdentityGone = "identity_gone"
)

// sessionChallenge is the WWW-Authenticate value on the 401 that means the request has
// no live session. The SPA sends the person to the login page on it and on nothing else:
// a handler's own 401 (the calendar not yet authorized, a relayed upstream refusal)
// arrives while the session is still valid (web/src/api/sessionExpiry.ts).
const sessionChallenge = "Session"

// userAgentLogCap bounds the user agent a refusal logs; a header is attacker-sized.
const userAgentLogCap = 160

func (d AuthDeps) missingOrRefused(r *http.Request) string {
	if d.SessionCookieName == "" {
		return refusedNoCookie
	}
	if _, err := r.Cookie(d.SessionCookieName); err != nil {
		return refusedNoCookie
	}
	return refusedSession
}

// refuseSession logs why the request has no session, then sends it to the login page.
//
// A cookie-less API call is logged at debug: it is what a scanner, or a tab left open after
// signing out, sends all day, and it says nothing about a person losing a session. Every
// other refusal is info, a navigation without a cookie included -- the case the iPad report
// needs to see.
func (d AuthDeps) refuseSession(w http.ResponseWriter, r *http.Request, reason string) {
	navigation := wantsHTML(r)
	level := slog.LevelInfo
	if reason == refusedNoCookie && !navigation {
		level = slog.LevelDebug
	}
	userAgent := r.UserAgent()
	if len(userAgent) > userAgentLogCap {
		userAgent = userAgent[:userAgentLogCap]
	}
	slog.Log(r.Context(), level, "web session refused",
		"reason", reason, "method", r.Method, "path", r.URL.Path,
		"navigation", navigation, "user_agent", userAgent)
	if page, ok := d.withheldFrom(r, reason); ok {
		askAgainFromOurOrigin(w, page)
		return
	}
	d.redirectToLogin(w, r)
}

// withheldFrom is the page to ask again when the browser may be holding the session cookie back:
// the cookie is SameSite=Strict, so a navigation that starts outside our origin comes without it
// and a signed-in person looks signed out.
//
// It does not loop: the page that asks again is ours and is the source of the second navigation, so
// that one is same-origin (https://www.w3.org/TR/fetch-metadata/#sec-fetch-site-header), and a
// person with no session then gets the ordinary login. The exception is a window opened from a
// sandboxed frame without allow-popups-to-escape-sandbox: its origin is opaque, every navigation
// is cross-site, and it asks for ever. No frame of Aura or of its mail client opens such a window.
func (d AuthDeps) withheldFrom(r *http.Request, reason string) (string, bool) {
	if reason != refusedNoCookie || !wantsHTML(r) ||
		!headerIs(r, "Sec-Fetch-Site", "cross-site") || !headerIs(r, "Sec-Fetch-Mode", "navigate") {
		return "", false
	}
	if r.URL.Path == MailEdgeIdentityPath {
		return mailConsentReturn(r)
	}
	return d.cockpitPage(r)
}

// cockpitRoute matches the routes main.tsx draws the cockpit on.
var cockpitRoute = regexp.MustCompile(`^/(|new|c/[^/]+|(documents|mail)(/.*)?)$`)

// cockpitPage is the cockpit page r asks for. A tap on a notification and the installed app's
// icon both open one from outside (measured 2026-12-23, Chrome 159 on Android). Asking for it
// again gives nothing away: ShellRoute says it is the static shell, which holds no data and
// changes nothing, and what the shell then calls still needs the Strict cookie.
func (d AuthDeps) cockpitPage(r *http.Request) (string, bool) {
	// r.URL has already lost the host of a request line that names one.
	requested, ok := plainPath(r.RequestURI)
	if !ok || strings.IndexFunc(requested, unicode.IsControl) >= 0 || !cockpitRoute.MatchString(requested) ||
		d.ShellRoute == nil || !d.ShellRoute(r) {
		return "", false
	}
	return r.RequestURI, true
}

// redirectToLogin sends a browser navigation (Accept: text/html GET) to the login page
// with 302, but answers an API/XHR request with a plain 401 — so a fetch() gets a clean
// status code instead of an HTML login page it cannot use.
func (d AuthDeps) redirectToLogin(w http.ResponseWriter, r *http.Request) {
	if wantsHTML(r) {
		http.Redirect(w, r, d.loginTarget(r), http.StatusFound) //nolint:gosec // always the same-origin login path; the request URI only rides in next, query-escaped, and the SPA re-checks it with safeReturnPath.
		return
	}
	w.Header().Set("WWW-Authenticate", sessionChallenge)
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

// loginTarget is the login page, carrying in `next` the page a refused navigation asked
// for, so signing in lands there again -- what the SPA's own expiry redirect already does
// (web/src/api/sessionExpiry.ts). The root needs no `next`, and an /api/ path is left out:
// the SPA routes `next` client-side, and an /api/ URL is a file or a response, not a page
// it can show. The mail-client check is the exception: its page is the one forward_auth
// asked about.
func (d AuthDeps) loginTarget(r *http.Request) string {
	if r.URL.Path == MailEdgeIdentityPath {
		if page, ok := mailClientPage(r.Header.Values("X-Forwarded-Uri")); ok {
			return d.loginPath() + "?next=" + url.QueryEscape(page)
		}
		return d.loginPath()
	}
	if r.URL.Path == "/" || strings.HasPrefix(r.URL.Path, "/api/") {
		return d.loginPath()
	}
	return d.loginPath() + "?next=" + url.QueryEscape(r.URL.RequestURI())
}

// mailClientPrefix is where Caddy serves Gofer's web client (caddy/Caddyfile).
const mailClientPrefix = "/MailClient/"

// mailClientPage is the page Caddy's forward_auth asked about, from the X-Forwarded-Uri it
// sets: kept only as one plain path inside the mail client, so `next` can never leave it. Its
// query is kept: it is part of the page, and the whole value rides query-escaped.
func mailClientPage(forwarded []string) (string, bool) {
	if len(forwarded) != 1 {
		return "", false
	}
	requested, ok := plainPath(forwarded[0])
	if !ok || !strings.HasPrefix(requested, mailClientPrefix) {
		return "", false
	}
	return forwarded[0], true
}

// plainPath is the decoded path of raw when raw is one root-relative path, already clean, with
// no backslash or control character: nothing a browser could take for another site's address.
func plainPath(raw string) (string, bool) {
	if strings.ContainsRune(raw, '\\') || strings.IndexFunc(raw, unicode.IsControl) >= 0 {
		return "", false
	}
	page, err := url.ParseRequestURI(raw)
	if err != nil || page.Scheme != "" || page.Host != "" || page.Opaque != "" {
		return "", false
	}
	p := page.Path
	clean := path.Clean(p)
	if strings.HasSuffix(p, "/") && clean != "/" {
		clean += "/"
	}
	if !strings.HasPrefix(p, "/") || strings.ContainsRune(p, '\\') || clean != p {
		return "", false
	}
	return p, true
}

// mailConsentCallbackPath is where Google's consent for a mailbox returns, through the
// aura-connect relay: Gofer's callback under mailClientPrefix.
const mailConsentCallbackPath = mailClientPrefix + "auth/google/mailbox/callback"

// mailConsentReturn is the page to ask again when forward_auth asks about Google's consent coming
// back to the mailbox callback, a navigation that starts on the relay's site. The callback cannot
// be a public route as the retired PIM's was, because Gofer needs to know who the person is.
func mailConsentReturn(r *http.Request) (string, bool) {
	if !headerIs(r, "X-Forwarded-Method", http.MethodGet) {
		return "", false
	}
	page, ok := mailClientPage(r.Header.Values("X-Forwarded-Uri"))
	if !ok {
		return "", false
	}
	requested, _, _ := strings.Cut(page, "?")
	return page, requested == mailConsentCallbackPath
}

func headerIs(r *http.Request, name, want string) bool {
	values := r.Header.Values(name)
	return len(values) == 1 && values[0] == want
}

// askAgainFromOurOrigin answers with a page that asks for page once more. The status is never a
// 2xx: Caddy's forward_auth reads one as a yes, and would pass the request on with no identity
// (https://caddyserver.com/docs/caddyfile/directives/forward_auth). Browsers follow the refresh on
// a 401, and the second request carries the cookie (measured 2026-12-12, Chromium 153 and WebKit
// 26.5). page may carry Google's code and state, so nothing may keep or refer it.
func askAgainFromOurOrigin(w http.ResponseWriter, page string) {
	target := html.EscapeString(page)
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("WWW-Authenticate", sessionChallenge)
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = io.WriteString(w, `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">`+
		`<meta http-equiv="refresh" content="0;url=`+target+`"><title>Aura</title></head><body>`+
		`<p><a href="`+target+`">Continua in Aura</a> · <a lang="en" href="`+target+`">Continue in Aura</a></p></body></html>`)
}
