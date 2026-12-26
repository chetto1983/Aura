// Package passwordqueue bounds how many password hashes Aura computes at once.
//
// Authula and Aura hash with argon2id at 64 MiB, so N sign-ins at once hold N × 64 MiB, and the
// garbage collector lets the heap double before it runs: 16 sign-ins took Aura from 140 to
// 1,187 MiB, and killed it under 768 MiB (prd.md §17, 2026-12-26). The hash is unchanged; a
// request past the slots waits for one. argon2id already spreads one hash over four threads, so
// on a small host one slot keeps the CPU as busy as sixteen.
package passwordqueue

import (
	"context"
	"net/http"
	"sync/atomic"
)

var slots atomic.Pointer[chan struct{}]

func init() { Size(1) }

// Size sets how many hashes may run at once, at least one. It is called at boot, before the
// first request; a hash already holding a slot of the old queue releases into it.
func Size(n int) {
	q := make(chan struct{}, max(n, 1))
	slots.Store(&q)
}

// Slots is the number of hashes that may run at once.
func Slots() int { return cap(*slots.Load()) }

// Hold waits for a slot and returns its release, or ctx's error if ctx ends first.
func Hold(ctx context.Context) (func(), error) {
	q := *slots.Load()
	select {
	case q <- struct{}{}:
		return func() { <-q }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Acquire waits for a slot and returns its release, for a hash with no request to give up.
func Acquire() func() {
	q := *slots.Load()
	q <- struct{}{}
	return func() { <-q }
}

// Middleware queues the POST requests of an authentication handler, the ones that hash or
// verify a password; any other method passes at once.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		release, err := Hold(r.Context())
		if err != nil {
			w.Header().Set("Retry-After", "1")
			http.Error(w, "sign-in is busy, try again", http.StatusServiceUnavailable)
			return
		}
		defer release()
		next.ServeHTTP(w, r)
	})
}
