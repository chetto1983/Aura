package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The PIM's Google callback was the one sidecar path a browser reached without its session
// cookie. With the PIM gone nothing is public there any more: without a session, none of these
// paths reaches the AG-UI handler.
func TestNoSidecarCallbackReachesTheHandlerWithoutASession(t *testing.T) {
	const localID = "00000000-0000-0000-0000-000000000001"
	var hits []string
	aguiHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.Method+" "+r.URL.Path)
		_, _ = io.WriteString(w, `{}`)
	})
	handler, err := newServeHandler(aguiHandler, authulaTestDeps(localID, memberIdentities{id: localID}), &fakeAuthulaProvider{}, "")
	if err != nil {
		t.Fatalf("newServeHandler: %v", err)
	}
	for _, tt := range []struct{ method, path string }{
		{http.MethodGet, "/admin/auth/google/callback"},
		{http.MethodPost, "/admin/auth/google/callback"},
		{http.MethodGet, "/api/governance/mcp/authorization/callback"},
		{http.MethodGet, "/api/connect/pim/accounts/work/google/start"},
		{http.MethodGet, "/admin/accounts"},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
		if len(hits) != 0 {
			t.Fatalf("%s %s without a session reached the handler (%d)", tt.method, tt.path, rec.Code)
		}
	}
}
