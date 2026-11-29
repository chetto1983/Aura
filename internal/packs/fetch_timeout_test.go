package packs

import (
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/testenv"
)

// silentRemote accepts every connection and never answers, as a remote that stalls mid-clone
// does. It holds the connections open until the test ends.
func silentRemote(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var held []net.Conn
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, conn)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range held {
			_ = c.Close()
		}
	})
	return "http://" + ln.Addr().String() + "/"
}

// A remote that never answers costs a git call its bound, not the turn or the request waiting
// on it: the head check, the default-branch clone and the pinned fetch each return an error
// that says so.
func TestAStalledRemoteIsBounded(t *testing.T) {
	testenv.Executable(t, "git")
	const bound = 300 * time.Millisecond
	fetcher := GitFetcher{BaseURL: silentRemote(t), Timeout: bound}
	for name, call := range map[string]func() error{
		"head":   func() error { _, err := fetcher.Head(t.Context(), "owner/repo"); return err },
		"clone":  func() error { _, err := fetcher.Fetch(t.Context(), "owner/repo", t.TempDir(), ""); return err },
		"pinned": func() error { _, err := fetcher.Fetch(t.Context(), "owner/repo", t.TempDir(), fakeCommit); return err },
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			err := call()
			if err == nil || !strings.Contains(err.Error(), "did not answer within 300ms") {
				t.Fatalf("err = %v, want the bound named", err)
			}
			if took := time.Since(start); took > bound+gitWaitDelay+5*time.Second {
				t.Fatalf("a stalled remote held the call %s", took)
			}
		})
	}
}

func TestTheDefaultGitBound(t *testing.T) {
	t.Parallel()
	if got := (GitFetcher{}).timeout(); got != defaultGitTimeout {
		t.Fatalf("timeout = %s, want %s", got, defaultGitTimeout)
	}
}
