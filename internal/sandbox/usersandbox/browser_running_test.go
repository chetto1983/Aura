package usersandbox

import (
	"context"
	"testing"

	"github.com/chetto1983/aura/internal/identityctx"
)

// A look at a browser finds the caller's own running box and leaves every box as it was.
func TestRunningBrowserIsTheCallersOwnAndStartsNothing(t *testing.T) {
	backend := &chromeBackend{t: t, running: []BoxHandle{
		{ContainerID: "c-bob", IdentityID: "bob", Kind: Browser},
		{ContainerID: "c-alice", IdentityID: "alice", Kind: Browser},
	}}
	r := NewSandboxRouter(backend, unitSandboxConfig())
	h, ok, err := r.RunningBrowser(identityctx.WithIdentityID(context.Background(), "alice"))
	if err != nil || !ok || h.ContainerID != "c-alice" {
		t.Fatalf("RunningBrowser = %+v, %v, %v, want alice's box", h, ok, err)
	}
	// Not another's, and not one whose name only starts the same.
	for _, id := range []string{"carol", "ali", ""} {
		if h, ok, err := r.RunningBrowser(identityctx.WithIdentityID(context.Background(), id)); ok || err != nil {
			t.Fatalf("RunningBrowser for %q = %+v, %v, %v, want none", id, h, ok, err)
		}
	}
	if len(backend.resolved) != 0 || r.watching("alice") || len(r.handles) != 0 {
		t.Fatalf("a look resolved, watched or tracked a box: %d resolves, %v", len(backend.resolved), r.handles)
	}
}

func TestRunningBrowserWithNoBackendIsAnError(t *testing.T) {
	var r *SandboxRouter
	if _, ok, err := r.RunningBrowser(context.Background()); ok || err == nil {
		t.Fatalf("RunningBrowser on a nil router = %v, %v", ok, err)
	}
}
