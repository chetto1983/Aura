package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The pages asked again for a person who opens Aura from outside are the ones main.tsx draws the
// cockpit on, through the daemon's own mux: one added there and forgotten in internal/agui would
// send its reader to sign in again.
func TestCockpitRoutesOpenedFromOutsideAreAskedAgain(t *testing.T) {
	source, err := os.ReadFile("../../web/src/main.tsx")
	if err != nil {
		t.Fatal(err)
	}
	const localID = "00000000-0000-0000-0000-000000000001"
	unreached := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("%s reached the AG-UI handler", r.URL.Path)
	})
	handler, err := newServeHandler(unreached, authulaTestDeps(localID, wiringIdentities{id: localID}), &fakeAuthulaProvider{}, "")
	if err != nil {
		t.Fatalf("newServeHandler: %v", err)
	}
	open := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Accept", "text/html")
		req.Header.Set("Sec-Fetch-Mode", "navigate")
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	asksAgain := func(rec *httptest.ResponseRecorder, path string) bool {
		return rec.Code == http.StatusUnauthorized && strings.Contains(rec.Body.String(), `content="0;url=`+path+`"`)
	}

	cockpit := 0
	parameter := regexp.MustCompile(`:\w+|\*`)
	for _, route := range regexp.MustCompile(`\{ path: '(/[^']*)', element: (.*) \}`).FindAllStringSubmatch(string(source), -1) {
		path, want := parameter.ReplaceAllString(route[1], "x"), route[2] == "cockpit"
		if want {
			cockpit++
		}
		if rec := open(path); asksAgain(rec, path) != want {
			t.Errorf("GET %s = %d %q, want asked again: %t", path, rec.Code, rec.Header().Get("Location"), want)
		}
	}
	if cockpit < 3 {
		t.Fatalf("main.tsx draws the cockpit on %d routes, want at least /, /c/:id and /documents/*", cockpit)
	}
	if rec := open("/documents"); !asksAgain(rec, "/documents") {
		t.Errorf("GET /documents = %d, want it asked again", rec.Code)
	}
	for _, path := range []string{"/api/me", "/api/nope", "/agent/typo", "/threads/x", "/oauth/authorize", "/assets/nope.js", "/index.html"} {
		if rec := open(path); rec.Code != http.StatusFound || !strings.HasPrefix(rec.Header().Get("Location"), "/login") {
			t.Errorf("GET %s = %d Location %q, want the login page", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}
