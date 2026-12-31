package chatgptplan

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/chetto1983/aura/internal/browserlogin"
)

// The page says a failed start in the person's language, so the status names it.
func TestStatusNamesWhyAStartFailed(t *testing.T) {
	for _, test := range []struct {
		code string
		err  error
	}{
		{"open_failed", errors.New("SECRET-browser-output")},
		{"browser_busy", fmt.Errorf("%w: SECRET-browser-output", browserlogin.ErrNoFreeBrowser)},
	} {
		s := newOIDC(t).service(t, t.TempDir())
		l := newBrowserLauncher()
		l.open = func(context.Context, *browserFixture) error { return test.err }
		if _, err := testBrowserLogin(t, s, l).Start(ownerContext("alice"), "alice", "attempt-alice"); err == nil {
			t.Fatal("a start without a browser succeeded")
		}
		if status, err := s.Status(ownerContext("alice"), "alice"); err != nil || status.Status != "error" || status.Code != test.code {
			t.Fatalf("status = %+v %v, want code %q", status, err, test.code)
		}
	}
	s := newOIDC(t).service(t, t.TempDir())
	for message, code := range map[string]string{startTimedOut: "start_timeout", "chatgpt plan: authorization was declined": ""} {
		s.failBrowser("alice", "", message)
		if status, err := s.Status(ownerContext("alice"), "alice"); err != nil || status.Error != message || status.Code != code {
			t.Fatalf("status = %+v %v, want code %q", status, err, code)
		}
	}
}

func TestBrowserServiceStaleFailureCannotMutateReplacement(t *testing.T) {
	f := newOIDC(t)
	s := f.service(t, t.TempDir())
	old, _ := f.authorization(t, s, "alice")
	fresh, err := s.Start(ownerContext("alice"), "alice", "http://127.0.0.1:8088/auth/callback")
	if err != nil {
		t.Fatal(err)
	}
	s.cancelBrowser("alice", old.AuthURL)
	s.failBrowser("alice", old.AuthURL, "stale")
	s.failBrowser("alice", "", "startup failed")
	if status, err := s.Status(ownerContext("alice"), "alice"); err != nil || status.Status != "authorization_required" || s.flows["alice"].flow != fresh {
		t.Fatal("stale browser cleanup replaced the current flow")
	}
}
