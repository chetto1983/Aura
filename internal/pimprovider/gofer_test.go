package pimprovider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"
)

type staticApps map[string]App

func (s staticApps) Get(_ context.Context, provider string) (App, error) {
	app, ok := s[provider]
	if !ok {
		return App{}, ErrNotConfigured
	}
	return app, nil
}

// bootGofer refuses the first refusals requests, then takes every app, recording which it took.
type bootGofer struct {
	mu       sync.Mutex
	refusals int
	asked    int
	took     []string
}

func (g *bootGofer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked++
	if g.asked <= g.refusals {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	g.took = append(g.took, r.URL.Path)
	w.WriteHeader(http.StatusNoContent)
}

func (g *bootGofer) counts() (asked int, took []string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.asked, slices.Sorted(slices.Values(g.took))
}

func bootPush(t *testing.T, gofer *bootGofer) *GoferApps {
	t.Helper()
	srv := httptest.NewServer(gofer)
	t.Cleanup(srv.Close)
	push := NewGoferApps(srv.URL+"/MailClient", "admin-secret")
	push.firstPause = time.Millisecond
	push.attempts = 4
	return push
}

var bootApps = staticApps{
	Google:       {Provider: Google, ClientID: "g", ClientSecret: "s"},
	Microsoft365: {Provider: Microsoft365, ClientID: "m", TenantID: "organizations"},
}

// aura-gofer starts after aura, so the boot push meets a Gofer that is not there yet.
func TestMailProviderAppsPushedAtBoot(t *testing.T) {
	gofer := &bootGofer{refusals: 3}
	bootPush(t, gofer).PushAll(t.Context(), bootApps)

	_, took := gofer.counts()
	if want := []string{"/MailClient/instance/providers/google", "/MailClient/instance/providers/microsoft365"}; !slices.Equal(took, want) {
		t.Fatalf("Gofer took %v, want %v (an unconfigured provider is never sent)", took, want)
	}
}

func TestMailProviderAppsBootPushIsBounded(t *testing.T) {
	gofer := &bootGofer{refusals: 1 << 30}
	bootPush(t, gofer).PushAll(t.Context(), bootApps)
	if asked, took := gofer.counts(); asked != 4*len(bootApps) || len(took) != 0 {
		t.Fatalf("Gofer was asked %d times and took %v, want %d refusals", asked, took, 4*len(bootApps))
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	gofer = &bootGofer{refusals: 1 << 30}
	push := bootPush(t, gofer)
	push.firstPause = time.Hour
	done := make(chan struct{})
	go func() { push.PushAll(ctx, bootApps); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the boot push outlived shutdown")
	}
}

func TestMailProviderAppsNotPushedWithoutSecret(t *testing.T) {
	if NewGoferApps("http://aura-gofer:8090/MailClient", " ") != nil {
		t.Fatal("a blank secret must leave the push off: Gofer's instance routes are off without one")
	}
}
