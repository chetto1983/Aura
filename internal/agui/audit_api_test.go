package agui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/llm"
	"github.com/chetto1983/aura/internal/redact"
)

// fakeAuditReader answers ListActivityForIdentity from an in-memory slice so the handler
// projection + sanitization are exercised without a DB (the UNION query is covered by the
// db_integration tier).
type fakeAuditReader struct {
	events    []AuditEvent
	err       error
	gotID     string
	gotLimit  int
	gotOffset int
	callCount int
}

func (f *fakeAuditReader) ListActivityForIdentity(_ context.Context, id string, limit, offset int) ([]AuditEvent, error) {
	f.callCount++
	f.gotID, f.gotLimit, f.gotOffset = id, limit, offset
	if f.err != nil {
		return nil, f.err
	}
	return f.events, nil
}

// fakeIdentityAdmin answers the roster + capability-management seam from in-memory maps.
type fakeIdentityAdmin struct {
	identities []identity.Identity
	caps       map[string][]string
	granted    []string // "id|cap"
	revoked    []string // "id|cap"
	grantErr   error
	revokeErr  error
	listErr    error
}

func (f *fakeIdentityAdmin) ListIdentities(context.Context) ([]identity.Identity, error) {
	return f.identities, f.listErr
}

// GetIdentityByID answers from the same roster slice ListIdentities serves, so a test that
// seeds one identity gets a consistent name from both reads. An unknown id is a miss, which
// is the case handleMe degrades on rather than failing the whole /api/me read.
func (f *fakeIdentityAdmin) GetIdentityByID(_ context.Context, id string) (identity.Identity, error) {
	for _, idn := range f.identities {
		if idn.ID == id {
			return idn, nil
		}
	}
	return identity.Identity{}, errors.New("identity not found")
}

func (f *fakeIdentityAdmin) ListCapabilities(_ context.Context, id string) ([]string, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.caps[id], nil
}

func (f *fakeIdentityAdmin) GrantCapability(_ context.Context, id, cap string) error {
	if f.grantErr != nil {
		return f.grantErr
	}
	f.granted = append(f.granted, id+"|"+cap)
	f.caps[id] = append(f.caps[id], cap)
	return nil
}

func (f *fakeIdentityAdmin) RevokeCapability(_ context.Context, id, cap string) error {
	if f.revokeErr != nil {
		return f.revokeErr
	}
	f.revoked = append(f.revoked, id+"|"+cap)
	return nil
}

// HasCapability answers the 37F-13/WEBSHARE-04 share.public mint-time gate the same way
// *identity.Store does: an exact match in the in-memory grant map, and nothing else. It
// used to treat '*' as match-all, which the Store stopped doing when migration 0121
// retired the wildcard -- its query is `capability = $2` -- so a fake still honouring it
// would let a test pass on an authorization production refuses.
func (f *fakeIdentityAdmin) HasCapability(_ context.Context, id, cap string) (bool, error) {
	return slices.Contains(f.caps[id], cap), nil
}

func TestHandleMeReturnsCallerCapabilities(t *testing.T) {
	admin := &fakeIdentityAdmin{caps: map[string][]string{testLocalID: {"agent.run", "governance.write"}}}
	s := &Server{idAdmin: admin}
	req := withPrincipal(httptest.NewRequest(http.MethodGet, "/api/me", nil), testLocalID)
	rec := httptest.NewRecorder()
	s.handleMe(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var out meDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.IdentityID != testLocalID {
		t.Fatalf("identity_id = %q, want %q", out.IdentityID, testLocalID)
	}
	// handleMe returns the store's list verbatim, so the wire carries exactly the grants.
	if len(out.Capabilities) != 2 || out.Capabilities[0] != "agent.run" || out.Capabilities[1] != "governance.write" {
		t.Fatalf("capabilities = %v, want [agent.run governance.write]", out.Capabilities)
	}
}

// TestHandleMeReturnsConfiguredContextWindow covers the cockpit footer gauge bug: /api/me
// must carry the LIVE llm.Config.ContextWindow (e.g. a 128K local model), not leave the
// frontend to fall back to the DeepSeek-V4 1M default (footerMetrics.DEFAULT_CONTEXT_WINDOW).
func TestHandleMeReturnsConfiguredContextWindow(t *testing.T) {
	admin := &fakeIdentityAdmin{caps: map[string][]string{testLocalID: {"agent.run"}}}
	s := &Server{idAdmin: admin, contextWindow: 131072}
	req := withPrincipal(httptest.NewRequest(http.MethodGet, "/api/me", nil), testLocalID)
	rec := httptest.NewRecorder()
	s.handleMe(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var out meDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if out.ContextWindow != 131072 {
		t.Fatalf("context_window = %d, want 131072", out.ContextWindow)
	}
}

// TestSetContextWindowWiresServer covers the SetContextWindow setter the daemon
// composition root calls (mirrors SetAuditStore/SetIdentityAdmin) — a Server built via
// NewServer with no ContextWindow set answers 0 until wired.
func TestSetContextWindowWiresServer(t *testing.T) {
	s := NewServer(nil, nil, ServerConfig{})
	if s.contextWindow != 0 {
		t.Fatalf("contextWindow = %d, want 0 before SetContextWindow", s.contextWindow)
	}
	s.SetContextWindow(131072)
	if s.contextWindow != 131072 {
		t.Fatalf("contextWindow = %d, want 131072 after SetContextWindow", s.contextWindow)
	}
}

func TestActiveContextWindowReadsHotRuntimeSnapshot(t *testing.T) {
	s := NewServer(&scriptedRunner{}, nil, ServerConfig{})
	runtime := llm.NewRuntime(nil, llm.Config{ContextWindow: 81920})
	s.SetContextWindow(1_000_000)
	s.SetLLMRuntime(runtime)
	if got := s.activeContextWindow(); got != 81920 {
		t.Fatalf("active context = %d, want runtime context 81920", got)
	}
	runtime.Replace(nil, llm.Config{ContextWindow: 131072})
	if got := s.activeContextWindow(); got != 131072 {
		t.Fatalf("active context after hot swap = %d, want 131072", got)
	}
}

// TestHandleMeReportsWhetherPoliciesAreEnforced: under dev and local_trusted gateway.Decide
// returns before it reads a tool policy or a standing grant, and under server_production it
// reads policies but no grant; the cockpit learns both from here. The fields are present in
// both cases because false is the value the notices need, and an omitempty would drop exactly
// that one.
func TestHandleMeReportsWhetherPoliciesAreEnforced(t *testing.T) {
	for _, enforced := range []bool{true, false} {
		t.Run(strconv.FormatBool(enforced), func(t *testing.T) {
			s := NewServer(nil, nil, ServerConfig{PoliciesEnforced: enforced, GrantsApplied: !enforced})
			s.SetIdentityAdmin(&fakeIdentityAdmin{caps: map[string][]string{testLocalID: {"agent.run"}}})
			rec := httptest.NewRecorder()
			s.handleMe(rec, withPrincipal(httptest.NewRequest(http.MethodGet, "/api/me", nil), testLocalID))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			var out map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("decode: %v", err)
			}
			got, present := out["policies_enforced"]
			if !present || got != enforced {
				t.Fatalf("policies_enforced = %v (present %v), want %v", got, present, enforced)
			}
			if got, present := out["grants_applied"]; !present || got != !enforced {
				t.Fatalf("grants_applied = %v (present %v), want %v", got, present, !enforced)
			}
		})
	}
}

// TestHandleMeCarriesAccountState: the two account facts are on the wire whether true or
// false, and a reader error refuses the whole read, because a false totp_enabled would
// offer the security section's "turn on" over an enabled record.
func TestHandleMeCarriesAccountState(t *testing.T) {
	for _, state := range []AccountState{{}, {TOTPEnabled: true}, {PasswordChangeRequired: true}, {TOTPEnabled: true, PasswordChangeRequired: true}} {
		t.Run(fmt.Sprintf("%+v", state), func(t *testing.T) {
			s := NewServer(nil, nil, ServerConfig{})
			s.SetIdentityAdmin(&fakeIdentityAdmin{caps: map[string][]string{testLocalID: {"agent.run"}}})
			s.SetAccountStateReader(func(*http.Request) (AccountState, error) { return state, nil })
			rec := httptest.NewRecorder()
			s.handleMe(rec, withPrincipal(httptest.NewRequest(http.MethodGet, "/api/me", nil), testLocalID))
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			var out map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got, present := out["totp_enabled"]; !present || got != state.TOTPEnabled {
				t.Errorf("totp_enabled = %v (present %v), want %v", got, present, state.TOTPEnabled)
			}
			if got, present := out["password_change_required"]; !present || got != state.PasswordChangeRequired {
				t.Errorf("password_change_required = %v (present %v), want %v", got, present, state.PasswordChangeRequired)
			}
		})
	}

	t.Run("reader error", func(t *testing.T) {
		s := NewServer(nil, nil, ServerConfig{})
		s.SetIdentityAdmin(&fakeIdentityAdmin{caps: map[string][]string{testLocalID: {"agent.run"}}})
		s.SetAccountStateReader(func(*http.Request) (AccountState, error) {
			return AccountState{}, errors.New("authula down")
		})
		rec := httptest.NewRecorder()
		s.handleMe(rec, withPrincipal(httptest.NewRequest(http.MethodGet, "/api/me", nil), testLocalID))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
		if strings.Contains(rec.Body.String(), "totp_enabled") {
			t.Fatalf("a failed read still reported the account state: %s", rec.Body.String())
		}
	})
}

func TestHandleMeFallsBackToLocalWithoutPrincipal(t *testing.T) {
	admin := &fakeIdentityAdmin{caps: map[string][]string{testLocalID: {"agent.run"}}}
	s := &Server{idAdmin: admin}
	// No withPrincipal — the loopback-dev path (RequireAuth pass-through) must resolve local.
	rec := httptest.NewRecorder()
	s.handleMe(rec, httptest.NewRequest(http.MethodGet, "/api/me", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var out meDTO
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.IdentityID != localIdentityID {
		t.Fatalf("identity_id = %q, want local fallback %q", out.IdentityID, localIdentityID)
	}
}

func TestHandleMe503WhenUnwired(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handleMe(rec, httptest.NewRequest(http.MethodGet, "/api/me", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestHandleAdminAuditProjectsAndSanitizes(t *testing.T) {
	reader := &fakeAuditReader{events: []AuditEvent{
		{Source: "mcp", Action: "install", Target: "aura-memory", Detail: "postgres://user:pass@host:5432/db", CreatedAt: time.Unix(1000, 0).UTC()},
		{Source: "tool", Action: "end", Target: "shell_exec", Detail: "ok", CreatedAt: time.Unix(900, 0).UTC()},
	}}
	s := &Server{audit: reader}
	req := httptest.NewRequest(http.MethodGet, "/api/admin/audit?identity="+testLocalID+"&limit=10&offset=5", nil)
	rec := httptest.NewRecorder()
	s.handleAdminAudit(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if reader.gotID != testLocalID || reader.gotLimit != 10 || reader.gotOffset != 5 {
		t.Fatalf("store args = (%q,%d,%d), want (%q,10,5)", reader.gotID, reader.gotLimit, reader.gotOffset, testLocalID)
	}
	var out struct {
		Events []AuditEvent `json:"events"`
		Limit  int          `json:"limit"`
		Offset int          `json:"offset"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Events) != 2 {
		t.Fatalf("events = %d, want 2", len(out.Events))
	}
	if strings.Contains(out.Events[0].Detail, "pass") {
		t.Fatalf("DSN credential leaked to the wire: %q", out.Events[0].Detail)
	}
	if !strings.HasPrefix(out.Events[0].Detail, "postgres://"+redact.Placeholder) {
		t.Fatalf("detail = %q, want redacted DSN", out.Events[0].Detail)
	}
}

func TestHandleAdminAuditRejectsNonUUID(t *testing.T) {
	s := &Server{audit: &fakeAuditReader{}}
	rec := httptest.NewRecorder()
	s.handleAdminAudit(rec, httptest.NewRequest(http.MethodGet, "/api/admin/audit?identity=not-a-uuid", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHandleAdminAuditClampsLimit(t *testing.T) {
	reader := &fakeAuditReader{}
	s := &Server{audit: reader}
	// A hostile over-max limit clamps to auditMaxLimit; a negative offset clamps to 0.
	req := httptest.NewRequest(http.MethodGet, "/api/admin/audit?identity="+testLocalID+"&limit=99999&offset=-4", nil)
	s.handleAdminAudit(httptest.NewRecorder(), req)
	if reader.gotLimit != auditMaxLimit || reader.gotOffset != 0 {
		t.Fatalf("clamp = (limit %d, offset %d), want (%d, 0)", reader.gotLimit, reader.gotOffset, auditMaxLimit)
	}
}

func TestHandleAdminAudit503WhenUnwired(t *testing.T) {
	s := &Server{}
	rec := httptest.NewRecorder()
	s.handleAdminAudit(rec, httptest.NewRequest(http.MethodGet, "/api/admin/audit?identity="+testLocalID, nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestGrantCapabilityCallsStoreAndReturnsCaps(t *testing.T) {
	admin := &fakeIdentityAdmin{caps: map[string][]string{testLocalID: {"agent.run"}}}
	s := &Server{idAdmin: admin}
	body := strings.NewReader(`{"capability":"governance.write"}`)
	req := withPrincipal(httptest.NewRequest(http.MethodPost, "/api/admin/identities/"+testLocalID+"/capabilities", body), testLocalID)
	req.SetPathValue("id", testLocalID)
	rec := httptest.NewRecorder()
	s.handleGrantCapability(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if len(admin.granted) != 1 || admin.granted[0] != testLocalID+"|governance.write" {
		t.Fatalf("granted = %v, want [local|governance.write]", admin.granted)
	}
}

// TestGrantCapabilityRejectsInvalidName pre-Phase-2 expected 400: the malformed name
// reached the store, which rejected it. Phase 2's identity.CanGrantThroughAPI guard now
// runs first (02-02-PLAN.md Task 2a: "map every sentinel to 403") and refuses a
// grammar-invalid name before the store is ever called, so the response is 403 and the
// store's grantErr below is never consulted — kept as a fixture in case the guard and the
// store's own validateGrantInput ever diverge. See audit_api_branches_test.go's
// wildcard-managed subtest for the identical retirement reasoning.
func TestGrantCapabilityRejectsInvalidName(t *testing.T) {
	admin := &fakeIdentityAdmin{caps: map[string][]string{}, grantErr: identity.ErrInvalidCapability}
	s := &Server{idAdmin: admin}
	body := strings.NewReader(`{"capability":"NOT VALID"}`)
	req := withPrincipal(httptest.NewRequest(http.MethodPost, "/api/admin/identities/"+testLocalID+"/capabilities", body), testLocalID)
	req.SetPathValue("id", testLocalID)
	rec := httptest.NewRecorder()
	s.handleGrantCapability(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 (refused pre-store by the policy guard)", rec.Code)
	}
	if len(admin.granted) != 0 {
		t.Fatalf("granted = %v, want none — the store must never be reached for an invalid name", admin.granted)
	}
}

func TestGrantCapabilityRejectsNonUUIDTarget(t *testing.T) {
	s := &Server{idAdmin: &fakeIdentityAdmin{caps: map[string][]string{}}}
	req := withPrincipal(httptest.NewRequest(http.MethodPost, "/api/admin/identities/bad/capabilities", strings.NewReader(`{"capability":"x.y"}`)), testLocalID)
	req.SetPathValue("id", "bad")
	rec := httptest.NewRecorder()
	s.handleGrantCapability(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestRevokeCapabilityCallsStore(t *testing.T) {
	admin := &fakeIdentityAdmin{caps: map[string][]string{testLocalID: {"governance.write"}}}
	s := &Server{idAdmin: admin}
	req := withPrincipal(httptest.NewRequest(http.MethodDelete, "/api/admin/identities/"+testLocalID+"/capabilities/governance.write", nil), testLocalID)
	req.SetPathValue("id", testLocalID)
	req.SetPathValue("capability", "governance.write")
	rec := httptest.NewRecorder()
	s.handleRevokeCapability(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if len(admin.revoked) != 1 || admin.revoked[0] != testLocalID+"|governance.write" {
		t.Fatalf("revoked = %v, want [local|governance.write]", admin.revoked)
	}
}

func TestHandleAdminIdentitiesSanitizesNames(t *testing.T) {
	admin := &fakeIdentityAdmin{
		identities: []identity.Identity{{ID: testLocalID, Name: "token=sk-leak", Kind: "user"}},
		caps:       map[string][]string{testLocalID: {"agent.run"}},
	}
	s := &Server{idAdmin: admin}
	rec := httptest.NewRecorder()
	s.handleAdminIdentities(rec, httptest.NewRequest(http.MethodGet, "/api/admin/identities", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "sk-leak") {
		t.Fatalf("token leaked to the wire: %s", rec.Body.String())
	}
}

// TestAdminRoutesRefuseNonAdmin is the D-03/T-36-10-E server-side fail-closed proof: the
// admin audit + grant routes, mounted behind RequireCapability(governance.write) exactly as
// serve_webui_musr.go mounts them, return 403 for an authenticated NON-admin (holds
// agent.run, not governance.write) and 200 only once the capability is granted. Hiding the
// SPA controls is cosmetic; THIS gate is the boundary.
func TestAdminRoutesRefuseNonAdmin(t *testing.T) {
	s := &Server{
		audit:   &fakeAuditReader{},
		idAdmin: &fakeIdentityAdmin{caps: map[string][]string{testLocalID: {"agent.run"}}},
	}
	const govWrite = "governance.write"

	nonAdmin := testDeps("operator-secret") // local holds only agent.run
	gated := RequireCapability(http.HandlerFunc(s.handleAdminAudit), nonAdmin, govWrite)
	req := withPrincipal(httptest.NewRequest(http.MethodGet, "/api/admin/audit?identity="+testLocalID, nil), testLocalID)
	rec := httptest.NewRecorder()
	gated.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin audit status = %d, want 403", rec.Code)
	}

	// Same request once governance.write is granted -> the gate passes to the handler (200).
	adminDeps := testDeps("operator-secret")
	adminDeps.Identities = &fakeIdentities{
		known:        map[string]Identity{testLocalID: {ID: testLocalID, Name: "local", Kind: "user"}},
		capabilities: map[string]bool{testLocalID + "|" + govWrite: true},
	}
	gatedAdmin := RequireCapability(http.HandlerFunc(s.handleAdminAudit), adminDeps, govWrite)
	rec2 := httptest.NewRecorder()
	gatedAdmin.ServeHTTP(rec2, withPrincipal(httptest.NewRequest(http.MethodGet, "/api/admin/audit?identity="+testLocalID, nil), testLocalID))
	if rec2.Code != http.StatusOK {
		t.Fatalf("admin audit status = %d, want 200", rec2.Code)
	}
}
