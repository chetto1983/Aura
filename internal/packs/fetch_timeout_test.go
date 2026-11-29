package packs

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/testenv"
)

// silentRemote accepts every connection and never answers, as a remote that stalls mid-clone
// does. closed reports whether every connection it accepted was closed by the other end, which
// is git's remote helper dying.
func silentRemote(t *testing.T) (url string, closed func(within time.Duration) bool) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var accepted, ended int
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			accepted++
			mu.Unlock()
			go func() {
				defer func() { _ = conn.Close() }()
				_, _ = conn.Read(make([]byte, 1<<16)) // the request
				for {
					if _, err := conn.Read(make([]byte, 1<<16)); err != nil {
						mu.Lock()
						ended++
						mu.Unlock()
						return
					}
				}
			}()
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return "http://" + ln.Addr().String() + "/", func(within time.Duration) bool {
		for deadline := time.Now().Add(within); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			mu.Lock()
			done := accepted > 0 && ended == accepted
			mu.Unlock()
			if done {
				return true
			}
		}
		return false
	}
}

// A remote that never answers costs a fetch its one bound, not the turn or the request waiting
// on it: the head check, the default-branch clone and the pinned fetch each return an error that
// says so, and git's remote helper dies with git instead of lingering on the socket.
func TestAStalledRemoteIsBounded(t *testing.T) {
	testenv.Executable(t, "git")
	const bound = time.Second
	for name, call := range map[string]func(GitFetcher) error{
		"head":  func(g GitFetcher) error { _, err := g.Head(t.Context(), "owner/repo"); return err },
		"clone": func(g GitFetcher) error { _, err := g.Fetch(t.Context(), "owner/repo", t.TempDir(), ""); return err },
		"pinned": func(g GitFetcher) error {
			_, err := g.Fetch(t.Context(), "owner/repo", t.TempDir(), fakeCommit)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			url, closed := silentRemote(t)
			start := time.Now()
			err := call(GitFetcher{BaseURL: url, Timeout: bound})
			if err == nil || !strings.Contains(err.Error(), "did not answer within 1s") {
				t.Fatalf("err = %v, want the bound named", err)
			}
			if took := time.Since(start); took > bound+time.Second {
				t.Fatalf("a stalled remote held the fetch %s", took)
			}
			if !closed(2 * time.Second) {
				t.Fatal("git's remote helper outlived the bound: its connection is still open")
			}
		})
	}
}

// When the caller's own context ends first, the caller's error is what the fetch reports: the
// remote is not blamed for a deadline it never had.
func TestACallerDeadlineIsNotBlamedOnTheRemote(t *testing.T) {
	testenv.Executable(t, "git")
	url, _ := silentRemote(t)
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	_, err := GitFetcher{BaseURL: url, Timeout: time.Minute}.Fetch(ctx, "owner/repo", t.TempDir(), "")
	if !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("err = %v, want the caller's deadline", err)
	}
}

func TestTheDefaultGitBound(t *testing.T) {
	t.Parallel()
	if got := (GitFetcher{}).timeout(); got != defaultGitTimeout {
		t.Fatalf("timeout = %s, want %s", got, defaultGitTimeout)
	}
}
