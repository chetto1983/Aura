package plugins

import (
	"context"
	"errors"
	"sync"
	"testing"
)

// RemoveAt removes only the install it names: at another commit it refuses with nothing started,
// and the plugin stays; at the installed commit it removes as Remove does.
func TestRemoveAtRefusesAnotherCommit(t *testing.T) {
	t.Parallel()
	_, b := newWorld(t)
	reviewAndInstall(t, b)
	rep, err := b.RemoveAt(context.Background(), "admin", "p", commitB, false)
	if !errors.Is(err, ErrReinstalled) || rep.Started() {
		t.Fatalf("RemoveAt another commit = (%+v, %v), want ErrReinstalled with nothing started", rep, err)
	}
	if _, ok, _ := b.Get("p"); !ok {
		t.Fatal("a refused removal removed the plugin")
	}
	if _, err := b.RemoveAt(context.Background(), "admin", "p", "main", false); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("RemoveAt a branch = %v, want an invalid request", err)
	}
	if _, err := b.RemoveAt(context.Background(), "admin", "p", commitA, false); err != nil {
		t.Fatalf("RemoveAt the installed commit: %v", err)
	}
	if _, ok, _ := b.Get("p"); ok {
		t.Fatal("the record survived the removal")
	}
}

// The commit is read inside the backend's lock: a removal waiting behind an install compares the
// commit that install lands, so it can never remove an install it was not approved for. Not
// parallel: the wait is read from the goroutine dump, as in the Remove twin.
func TestRemoveAtWaitingOnAnInstallReadsItsCommit(t *testing.T) {
	w, b := newWorld(t)
	r, err := b.Review(context.Background(), "o/r/p")
	if err != nil {
		t.Fatalf("Review: %v", err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	w.library.onInstall = func() { once.Do(func() { close(entered); <-release }) }
	installed := make(chan error, 1)
	go func() {
		_, err := b.Install(context.Background(), "admin", InstallRequest{Ref: "o/r/p", Commit: r.Commit, Digest: r.Digest})
		installed <- err
	}()
	<-entered
	removed := make(chan error, 1)
	go func() {
		_, err := b.RemoveAt(context.Background(), "admin", "p", commitB, false)
		removed <- err
	}()
	waitParkedOnALock(t, "plugins.(*Backend).RemoveAt(")
	close(release)
	if err := <-installed; err != nil {
		t.Fatalf("Install: %v", err)
	}
	if err := <-removed; !errors.Is(err, ErrReinstalled) {
		t.Fatalf("RemoveAt = %v, want ErrReinstalled for the install that landed at %s", err, r.Commit)
	}
	if _, ok, _ := b.Get("p"); !ok {
		t.Fatal("the install that landed was removed")
	}
}
