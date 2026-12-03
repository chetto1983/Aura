//go:build db_integration

// The admin-set password changed through the daemon's own handler stack, against a real Authula
// on the isolated schema: the gate, the change route, the sessions it ends and the marker it
// clears.
//
//	go test -tags db_integration ./cmd/aura -run TestMePasswordChange -count=1 -p 1
//
// Env (no-skip-as-green): POSTGRES_PASSWORD, AURA_DB_URL, AURA_DB_MIGRATE_URL.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	authulamodels "github.com/Authula/authula/models"
	authulaservices "github.com/Authula/authula/services"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agui"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/testenv"
	"github.com/chetto1983/aura/internal/webauth"
)

const (
	changeTestOrigin = "http://127.0.0.1:9080"
	changeTestCSRF   = "me-password-change-test-csrf"
	// changeTestSecret stands in when the stack's own secret is not exported, as webauth's tests do.
	changeTestSecret = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
)

type changeTestStack struct {
	handler    http.Handler
	users      authulaservices.UserService
	identityID string
	userID     string
	email      string
}

// newChangeTestStack builds the daemon's handler over a fresh identity whose Authula user
// carries the admin-set password and the marker, as onboarding leaves it.
func newChangeTestStack(t *testing.T, ctx context.Context, password string) (*changeTestStack, *webauth.Provider, *pgxpool.Pool) {
	t.Helper()
	pool := bootstrapMigratedPool(t)
	secret := os.Getenv("AURA_AUTHULA_SECRET")
	if secret == "" {
		secret = changeTestSecret
	}
	provider, err := webauth.New(webauth.Config{
		DSN: testenv.Require(t, "AURA_DB_URL"), Secret: secret, TrustedOrigins: []string{changeTestOrigin},
	})
	if err != nil {
		t.Fatalf("webauth.New: %v", err)
	}
	t.Cleanup(func() { _ = provider.Close() })
	core := provider.CoreServices()

	identityID := uuid.NewString()
	email := "me-password-" + identityID[:8] + "@example.test"
	if _, err := pool.Exec(ctx, `INSERT INTO aura.identities (id, name, kind) VALUES ($1::uuid, $2, 'user')`, identityID, email); err != nil {
		t.Fatalf("seed identity: %v", err)
	}
	user, err := core.UserService.Create(ctx, email, email, true, nil, map[string]any{webauth.MustChangePasswordKey: true})
	if err != nil {
		t.Fatalf("create authula user: %v", err)
	}
	t.Cleanup(func() {
		_ = core.UserService.Delete(context.Background(), user.ID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM aura.identities WHERE id = $1::uuid`, identityID)
	})
	hash, err := core.PasswordService.Hash(password)
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if _, err := core.AccountService.Create(ctx, user.ID, email, authulamodels.AuthProviderEmail.String(), &hash); err != nil {
		t.Fatalf("create password account: %v", err)
	}
	linker := webauth.NewIdentityLinker(pool)
	if err := linker.LinkUser(ctx, identityID, user.ID); err != nil {
		t.Fatalf("link identity: %v", err)
	}

	server := agui.NewServer(nil, nil, agui.ServerConfig{})
	server.SetIdentityAdmin(identity.New(pool))
	deps := authulaSessionDeps("", identityCheckerAdapter{store: identity.New(pool)}, provider, webauth.NewValidator(provider, linker))
	wireAccountSecurity(server, deps, provider, pool)
	// A stand-in for an ordinary API route, so the test reads the gate and not a store.
	aguiHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/conversations" {
			w.WriteHeader(http.StatusOK)
			return
		}
		server.Mux().ServeHTTP(w, r)
	})
	handler, err := newServeHandler(aguiHandler, deps, provider, "")
	if err != nil {
		t.Fatalf("newServeHandler: %v", err)
	}
	return &changeTestStack{handler: handler, users: core.UserService, identityID: identityID, userID: user.ID, email: email}, provider, pool
}

func (s *changeTestStack) do(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.handler.ServeHTTP(rec, req)
	return rec
}

// signIn answers the session cookie, or nil when Authula refuses the password.
func (s *changeTestStack) signIn(t *testing.T, password string) *http.Cookie {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"email": s.email, "password": password})
	rec := s.do(changeTestPost("/auth/email-password/sign-in", string(body), nil))
	for _, c := range rec.Result().Cookies() {
		if c.Name == webauth.SessionCookieName && c.Value != "" {
			return &http.Cookie{Name: c.Name, Value: c.Value}
		}
	}
	return nil
}

func (s *changeTestStack) get(path string, session *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.AddCookie(session)
	return s.do(req)
}

func (s *changeTestStack) change(session *http.Cookie, current, next string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"current_password": current, "new_password": next})
	return s.do(changeTestPost("/api/me/password", string(body), session))
}

func (s *changeTestStack) marked(t *testing.T, ctx context.Context) bool {
	t.Helper()
	user, err := s.users.GetByID(ctx, s.userID)
	if err != nil || user == nil {
		t.Fatalf("read the authula user: %v", err)
	}
	return user.Metadata[webauth.MustChangePasswordKey] == true
}

func changeTestPost(path, body string, session *http.Cookie) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", changeTestOrigin)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	req.Header.Set(webauth.CSRFHeaderName, changeTestCSRF)
	req.AddCookie(&http.Cookie{Name: webauth.CSRFCookieName, Value: changeTestCSRF})
	if session != nil {
		req.AddCookie(session)
	}
	return req
}

func requireAnswer(t *testing.T, step string, rec *httptest.ResponseRecorder, code int, body string) {
	t.Helper()
	if rec.Code != code || (body != "" && strings.TrimSpace(rec.Body.String()) != body) {
		t.Fatalf("%s: %d %s, want %d %s", step, rec.Code, strings.TrimSpace(rec.Body.String()), code, body)
	}
}

func TestMePasswordChange(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const adminSet, chosen = "admin-set-Secret1", "chosen-by-me-Secret2"
	stack, _, _ := newChangeTestStack(t, ctx, adminSet)

	session := stack.signIn(t, adminSet)
	if session == nil {
		t.Fatal("the admin-set password did not sign in")
	}
	me := stack.get("/api/me", session)
	requireAnswer(t, "GET /api/me while marked", me, http.StatusOK, "")
	if !strings.Contains(me.Body.String(), `"password_change_required":true`) {
		t.Fatalf("/api/me = %s, want password_change_required true", me.Body.String())
	}
	requireAnswer(t, "an API route while marked", stack.get("/api/conversations", session), http.StatusForbidden, `{"error":"password_change_required"}`)
	shell := httptest.NewRequest(http.MethodGet, "/", nil)
	shell.Header.Set("Accept", "text/html")
	shell.AddCookie(session)
	requireAnswer(t, "the SPA shell while marked", stack.do(shell), http.StatusOK, "")

	requireAnswer(t, "a wrong current password", stack.change(session, "not-my-password", chosen), http.StatusBadRequest, `{"error":"wrong_current_password"}`)
	if !stack.marked(t, ctx) {
		t.Fatal("a refused change cleared the marker")
	}
	requireAnswer(t, "the same password", stack.change(session, adminSet, adminSet), http.StatusBadRequest, `{"error":"same_password"}`)
	requireAnswer(t, "the change", stack.change(session, adminSet, chosen), http.StatusNoContent, "")

	if stack.marked(t, ctx) {
		t.Fatal("the marker is still set after the change")
	}
	requireAnswer(t, "the old session", stack.get("/api/me", session), http.StatusUnauthorized, "")
	if stack.signIn(t, adminSet) != nil {
		t.Fatal("the admin-set password still signs in")
	}
	fresh := stack.signIn(t, chosen)
	if fresh == nil {
		t.Fatal("the new password does not sign in")
	}
	if me := stack.get("/api/me", fresh); !strings.Contains(me.Body.String(), `"password_change_required":false`) {
		t.Fatalf("/api/me after the change = %d %s", me.Code, me.Body.String())
	}
	requireAnswer(t, "an API route after the change", stack.get("/api/conversations", fresh), http.StatusOK, "")
}

// Two changes racing on one account: one wins, the other meets the new password.
func TestMePasswordChangeSerializesConcurrentChanges(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const adminSet = "admin-set-Secret1"
	stack, provider, pool := newChangeTestStack(t, ctx, adminSet)
	changer := newAuthulaPasswordChanger(provider.CoreServices(), pool)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() {
			errs[i] = changer.ChangePassword(ctx, stack.identityID, adminSet, "racer-"+string(rune('a'+i))+"-Secret3")
		})
	}
	wg.Wait()
	won, lost := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, agui.ErrWrongCurrentPassword):
			lost++
		default:
			t.Fatalf("a racing change failed otherwise: %v", err)
		}
	}
	if won != 1 || lost != 1 {
		t.Fatalf("won %d, lost %d; want one of each", won, lost)
	}
}

// A restart between the password write and the marker clear leaves the new password in force
// and the marker set: the next sign-in meets the change screen and can change again.
func TestMePasswordChangeRecoversAMarkerLeftSet(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const adminSet, written, final = "admin-set-Secret1", "written-before-crash-Secret4", "after-restart-Secret5"
	stack, provider, pool := newChangeTestStack(t, ctx, adminSet)
	writePasswordAlone(t, ctx, provider, pool, stack.identityID, written)
	session := stack.signIn(t, written)
	if session == nil {
		t.Fatal("the written password does not sign in")
	}
	requireAnswer(t, "an API route with the marker left set", stack.get("/api/conversations", session), http.StatusForbidden, `{"error":"password_change_required"}`)
	requireAnswer(t, "the change after the restart", stack.change(session, written, final), http.StatusNoContent, "")
	if stack.marked(t, ctx) {
		t.Fatal("the second change left the marker set")
	}
}

// writePasswordAlone writes a password and stops before the marker clear, as a restart between
// the two would.
func writePasswordAlone(t *testing.T, ctx context.Context, provider *webauth.Provider, pool *pgxpool.Pool, identityID, password string) {
	t.Helper()
	resetter := authulaPasswordResetter{core: provider.CoreServices(), pool: pool}
	userID, account, err := resetter.emailAccount(ctx, identityID)
	if err != nil {
		t.Fatalf("read the account: %v", err)
	}
	if err := resetter.replacePassword(ctx, userID, account, password); err != nil {
		t.Fatalf("write the password alone: %v", err)
	}
}

// With the marker left over a password the person already wrote, typing that password as both
// the current and the new one finishes the change instead of asking for a third password.
func TestMePasswordChangeFinishesAChangeWhoseMarkerWasLeftSet(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	const adminSet, written = "admin-set-Secret1", "written-before-crash-Secret4"
	stack, provider, pool := newChangeTestStack(t, ctx, adminSet)
	writePasswordAlone(t, ctx, provider, pool, stack.identityID, written)
	session := stack.signIn(t, written)
	if session == nil {
		t.Fatal("the written password does not sign in")
	}

	requireAnswer(t, "the admin-set password as both", stack.change(session, adminSet, adminSet), http.StatusBadRequest, `{"error":"wrong_current_password"}`)
	if !stack.marked(t, ctx) {
		t.Fatal("a wrong current password cleared the marker")
	}
	requireAnswer(t, "the written password as both", stack.change(session, written, written), http.StatusNoContent, "")
	if stack.marked(t, ctx) {
		t.Fatal("the marker is still set")
	}
	requireAnswer(t, "the session the change ran in", stack.get("/api/me", session), http.StatusUnauthorized, "")
	fresh := stack.signIn(t, written)
	if fresh == nil {
		t.Fatal("the written password no longer signs in")
	}
	requireAnswer(t, "an API route once finished", stack.get("/api/conversations", fresh), http.StatusOK, "")
	requireAnswer(t, "the same password once unmarked", stack.change(fresh, written, written), http.StatusBadRequest, `{"error":"same_password"}`)
}
