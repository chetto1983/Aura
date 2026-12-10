package agui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chetto1983/aura/internal/mcp"
)

const (
	testMediaUUID = "9f1c2d3e-4a5b-4c6d-8e7f-0a1b2c3d4e5f"
	testMediaSig  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

// crmMediaServer is the cockpit's mux with the CRM's media at base, and records answering payload.
func crmMediaServer(base string, records CRMRecords) http.Handler {
	s := NewServer(&scriptedRunner{}, &fakeConvStore{}, ServerConfig{})
	s.SetCRM(records)
	s.SetCRMMedia(base)
	return s.Mux()
}

// A read's signed links reach the browser on the daemon's route, with the separator Relaticle
// wrote and the answer's key order intact; a stable link and another host's link are left alone.
func TestCRMMediaLinksPointAtTheDaemon(t *testing.T) {
	base := "http://aura-crm:8080"
	signed := base + "/media/" + testMediaUUID + "?expires=1765400000"
	text := `{"zeta":"<a href=\"` + signed + `&amp;signature=` + testMediaSig + `\">a.pdf</a>",` +
		`"alpha":"` + signed + `&signature=` + testMediaSig + `",` +
		`"stable":"` + base + `/media/` + testMediaUUID + `",` +
		`"other":"http://elsewhere:8080/media/` + testMediaUUID + `?expires=1765400000&signature=` + testMediaSig + `"}`
	rec := crmGet(t, crmMediaServer(base+"/", &stubCRM{payload: mcp.ToolPayload{Text: text}}), "id-1", "/api/crm/notes/01abc")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	daemon := "/api/crm/media/" + testMediaUUID + "?expires=1765400000"
	want := `{"zeta":"<a href=\"` + daemon + `&amp;signature=` + testMediaSig + `\">a.pdf</a>",` +
		`"alpha":"` + daemon + `&signature=` + testMediaSig + `",` +
		`"stable":"` + base + `/media/` + testMediaUUID + `",` +
		`"other":"http://elsewhere:8080/media/` + testMediaUUID + `?expires=1765400000&signature=` + testMediaSig + `"}`
	if got := rec.Body.String(); got != want {
		t.Fatalf("body\n got %s\nwant %s", got, want)
	}
}

// Without a media base the answer is Relaticle's, untouched.
func TestCRMMediaUnsetLeavesAnswers(t *testing.T) {
	text := `{"a":"http://aura-crm:8080/media/` + testMediaUUID + `?expires=1&signature=` + testMediaSig + `"}`
	rec := crmGet(t, crmServer(&stubCRM{payload: mcp.ToolPayload{Text: text}}), "id-1", "/api/crm/notes/01abc")
	if rec.Body.String() != text {
		t.Fatalf("body %s", rec.Body)
	}
	rec = crmGet(t, crmServer(&stubCRM{}), "id-1", "/api/crm/media/"+testMediaUUID+"?expires=1&signature="+testMediaSig)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d", rec.Code)
	}
}

// The route forwards only the two signed parameters to the CRM's own address and hands back the
// file with the headers that keep it a download.
func TestCRMMediaForwardsTheSignedRequest(t *testing.T) {
	var got *http.Request
	crm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", `attachment; filename="a.pdf"`)
		w.Header().Set("Cache-Control", "no-store, private")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Set-Cookie", "relaticle_session=x")
		_, _ = w.Write([]byte("%PDF-1.4 body"))
	}))
	defer crm.Close()
	target := "/api/crm/media/" + testMediaUUID + "?expires=1765400000&signature=" + testMediaSig + "&extra=1"
	rec := crmGet(t, crmMediaServer(crm.URL, &stubCRM{}), "id-1", target)
	if rec.Code != http.StatusOK || rec.Body.String() != "%PDF-1.4 body" {
		t.Fatalf("status %d body %q", rec.Code, rec.Body)
	}
	if got.URL.Path != "/media/"+testMediaUUID || got.URL.RawQuery != "expires=1765400000&signature="+testMediaSig {
		t.Fatalf("forwarded %s?%s", got.URL.Path, got.URL.RawQuery)
	}
	for name, want := range map[string]string{
		"Content-Type":            "application/pdf",
		"Content-Disposition":     `attachment; filename="a.pdf"`,
		"Cache-Control":           "no-store, private",
		"Content-Security-Policy": "default-src 'none'; sandbox",
		"X-Content-Type-Options":  "nosniff",
		"Content-Length":          "13",
		"Set-Cookie":              "",
	} {
		if v := rec.Header().Get(name); v != want {
			t.Errorf("%s = %q, want %q", name, v, want)
		}
	}
}

// Relaticle's answers other than the file keep their meaning: an expired link, a missing file, a
// redirect never followed, a file larger than any Relaticle stores.
func TestCRMMediaRelaticleAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		handler http.HandlerFunc
		status  int
		code    string
	}{
		"expired": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }, http.StatusForbidden, "crm_media_expired"},
		"missing": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }, http.StatusNotFound, "not_found"},
		"redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://example.com/", http.StatusFound)
		}, http.StatusBadGateway, "crm_unreachable"},
		"too large": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "10485761")
			w.WriteHeader(http.StatusOK)
		}, http.StatusBadGateway, "crm_media_too_large"},
	} {
		t.Run(name, func(t *testing.T) {
			crm := httptest.NewServer(c.handler)
			defer crm.Close()
			rec := crmGet(t, crmMediaServer(crm.URL, &stubCRM{}), "id-1", "/api/crm/media/"+testMediaUUID+"?expires=1&signature="+testMediaSig)
			if rec.Code != c.status || crmErrorCode(t, rec)["error"] != c.code {
				t.Fatalf("status %d body %s", rec.Code, rec.Body)
			}
		})
	}
}

// A malformed link, or a request without a session, is refused before the CRM is called.
func TestCRMMediaRefusesBeforeAnyCall(t *testing.T) {
	calls := 0
	crm := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls++ }))
	defer crm.Close()
	handler := crmMediaServer(crm.URL, &stubCRM{})
	good := "?expires=1&signature=" + testMediaSig
	for target, status := range map[string]int{
		"/api/crm/media/" + strings.ToUpper(testMediaUUID) + good:                      http.StatusBadRequest,
		"/api/crm/media/" + testMediaUUID + "?expires=1&signature=" + testMediaSig[1:]: http.StatusBadRequest,
		"/api/crm/media/" + testMediaUUID + "?expires=x&signature=" + testMediaSig:     http.StatusBadRequest,
		"/api/crm/media/" + testMediaUUID + "?signature=" + testMediaSig:               http.StatusBadRequest,
		"/api/crm/media/..%2F..%2Fetc" + good:                                          http.StatusBadRequest,
	} {
		if rec := crmGet(t, handler, "id-1", target); rec.Code != status {
			t.Errorf("%s: status %d", target, rec.Code)
		}
	}
	if rec := crmGet(t, handler, "", "/api/crm/media/"+testMediaUUID+good); rec.Code != http.StatusUnauthorized {
		t.Errorf("no session: status %d", rec.Code)
	}
	if calls != 0 {
		t.Fatalf("the CRM was called %d times", calls)
	}
}
