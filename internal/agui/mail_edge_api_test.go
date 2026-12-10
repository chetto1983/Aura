package agui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/mcp"
)

const (
	mailEdgeAlex = "5c1f0e7a-0000-4000-8000-0000000000a1"
	mailEdgeSam  = "5c1f0e7a-0000-4000-8000-0000000000a2"
)

// fakeMailEdgeMint mints an unsigned JWT-shaped assertion naming the edge audience and the
// identity, valid for ttl from now(), and counts the mints per identity.
type fakeMailEdgeMint struct {
	mu    sync.Mutex
	now   func() time.Time
	ttl   time.Duration
	err   error
	calls map[string]int
	total atomic.Int32
}

func newFakeMailEdgeMint(now func() time.Time) *fakeMailEdgeMint {
	return &fakeMailEdgeMint{now: now, ttl: 15 * time.Minute, calls: map[string]int{}}
}

func (f *fakeMailEdgeMint) mint(_ context.Context, identityID string) (string, time.Time, error) {
	f.total.Add(1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", time.Time{}, f.err
	}
	f.calls[identityID]++
	expires := f.now().Add(f.ttl)
	claims, _ := json.Marshal(map[string]any{"aud": mcp.MailEdgeAudience, "sub": identityID, "exp": expires.Unix(), "n": f.calls[identityID]})
	return "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".sig", expires, nil
}

func mailEdgeRequest(t *testing.T, handler http.Handler, identityID string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/api/mail/edge-identity", nil)
	if identityID != "" {
		request = withPrincipal(request, identityID)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func assertionClaims(t *testing.T, raw string) map[string]any {
	t.Helper()
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatalf("assertion %q is not a JWT", raw)
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}

func TestMailEdgeIdentityMintsForSignedInHuman(t *testing.T) {
	fake := newFakeMailEdgeMint(time.Now)
	response := mailEdgeRequest(t, NewMailEdgeIdentityHandler(fake.mint), mailEdgeAlex)
	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d %s", response.Code, response.Body.String())
	}
	claims := assertionClaims(t, response.Header().Get(MailEdgeIdentityHeader))
	if claims["aud"] != mcp.MailEdgeAudience || claims["sub"] != mailEdgeAlex {
		t.Fatalf("claims = %v", claims)
	}
	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", response.Header().Get("Cache-Control"))
	}
}

func TestMailEdgeIdentityCachesPerIdentity(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var clock atomic.Int64
	clock.Store(now.UnixNano())
	fake := newFakeMailEdgeMint(func() time.Time { return time.Unix(0, clock.Load()) })
	handler := newMailEdgeIdentity(fake.mint, func() time.Time { return time.Unix(0, clock.Load()) })

	first := mailEdgeRequest(t, handler, mailEdgeAlex).Header().Get(MailEdgeIdentityHeader)
	second := mailEdgeRequest(t, handler, mailEdgeAlex).Header().Get(MailEdgeIdentityHeader)
	if first != second || fake.calls[mailEdgeAlex] != 1 {
		t.Fatalf("two calls minted %d times", fake.calls[mailEdgeAlex])
	}
	// 61 s before expiry the cached assertion is still served; at 59 s a new one is minted.
	clock.Store(now.Add(15*time.Minute - 61*time.Second).UnixNano())
	if got := mailEdgeRequest(t, handler, mailEdgeAlex).Header().Get(MailEdgeIdentityHeader); got != first {
		t.Fatal("reissued with more than 60 s left")
	}
	clock.Store(now.Add(15*time.Minute - 59*time.Second).UnixNano())
	third := mailEdgeRequest(t, handler, mailEdgeAlex).Header().Get(MailEdgeIdentityHeader)
	if third == first || fake.calls[mailEdgeAlex] != 2 {
		t.Fatalf("with less than 60 s left: minted %d times", fake.calls[mailEdgeAlex])
	}
	sam := mailEdgeRequest(t, handler, mailEdgeSam).Header().Get(MailEdgeIdentityHeader)
	if assertionClaims(t, sam)["sub"] != mailEdgeSam || fake.calls[mailEdgeSam] != 1 {
		t.Fatalf("Sam's assertion = %v", assertionClaims(t, sam))
	}
}

// Many first requests at once, as a page's assets arrive, mint once per identity and never
// hand one identity another's assertion.
func TestMailEdgeIdentityConcurrentFirstCalls(t *testing.T) {
	fake := newFakeMailEdgeMint(time.Now)
	handler := NewMailEdgeIdentityHandler(fake.mint)
	var wg sync.WaitGroup
	for i := range 64 {
		wg.Go(func() {
			identity := mailEdgeAlex
			if i%2 == 1 {
				identity = mailEdgeSam
			}
			response := mailEdgeRequest(t, handler, identity)
			if response.Code != http.StatusNoContent {
				t.Errorf("status = %d", response.Code)
				return
			}
			if sub := assertionClaims(t, response.Header().Get(MailEdgeIdentityHeader))["sub"]; sub != identity {
				t.Errorf("%s got %v's assertion", identity, sub)
			}
		})
	}
	wg.Wait()
	if fake.calls[mailEdgeAlex] != 1 || fake.calls[mailEdgeSam] != 1 {
		t.Fatalf("mints = %v", fake.calls)
	}
}

func TestMailEdgeIdentityRefusesNonHuman(t *testing.T) {
	fake := newFakeMailEdgeMint(time.Now)
	fake.err = ErrMailEdgeNotHuman
	response := mailEdgeRequest(t, NewMailEdgeIdentityHandler(fake.mint), mailEdgeAlex)
	if response.Code != http.StatusForbidden || response.Header().Get(MailEdgeIdentityHeader) != "" {
		t.Fatalf("non-human = %d %q", response.Code, response.Header().Get(MailEdgeIdentityHeader))
	}
}

// Every other failure refuses too, and nothing is cached: the next call mints again.
func TestMailEdgeIdentityFailsClosed(t *testing.T) {
	fake := newFakeMailEdgeMint(time.Now)
	fake.err = errors.New("postgres is down")
	handler := NewMailEdgeIdentityHandler(fake.mint)
	if response := mailEdgeRequest(t, handler, mailEdgeAlex); response.Code != http.StatusServiceUnavailable || response.Header().Get(MailEdgeIdentityHeader) != "" {
		t.Fatalf("failing mint = %d", response.Code)
	}
	fake.err = nil
	if response := mailEdgeRequest(t, handler, mailEdgeAlex); response.Code != http.StatusNoContent {
		t.Fatalf("after recovery = %d", response.Code)
	}
}

// With auth off (loopback dev) RequireAuth binds no principal: no assertion is minted for
// nobody.
func TestMailEdgeIdentityRefusesBlankPrincipal(t *testing.T) {
	fake := newFakeMailEdgeMint(time.Now)
	response := mailEdgeRequest(t, NewMailEdgeIdentityHandler(fake.mint), "")
	if response.Code != http.StatusUnauthorized || fake.total.Load() != 0 {
		t.Fatalf("blank principal = %d, %d mints", response.Code, fake.total.Load())
	}
}
