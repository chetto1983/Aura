package agui

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/chetto1983/aura/internal/approvalgrants"
	"github.com/chetto1983/aura/internal/approvalpolicies"
	"github.com/chetto1983/aura/internal/gateway"
)

// approval_policies_api.go serves what the authenticated principal decides about a tool before any
// card: their own ask/deny policies (prd.md §5, "A tool policy per identity", 2026-10-09), and the
// "always" that lets a connector's tool run alone. Like the grant routes it is owner-scoped with no
// identity parameter — each is a statement by one principal about their own agent. Setting another
// identity's policy is the CLI's job (`aura gateway policy`), run by the root operator.

// approvalPolicyStore is the narrow seam over *approvalpolicies.Store, declared at the
// consumer per D-A2-02.
type approvalPolicyStore interface {
	Set(ctx context.Context, identityID, tool, action string, policy approvalpolicies.Policy, setBy string) error
	List(ctx context.Context, identityID string) ([]approvalpolicies.Row, error)
	Clear(ctx context.Context, identityID, tool, action string) (bool, error)
}

// SetApprovalPolicyStore wires the durable policy store. Until set, the policy routes answer
// 503, the same optional-wiring posture as the grant routes.
func (s *Server) SetApprovalPolicyStore(store approvalPolicyStore) { s.approvalPolicies = store }

func (s *Server) registerApprovalPolicyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/approvals/policies", s.handleListApprovalPolicies)
	mux.HandleFunc("PUT /api/approvals/policies", s.handleSetApprovalPolicy)
	mux.HandleFunc("POST /api/approvals/policies/clear", s.handleClearApprovalPolicy)
	mux.HandleFunc("POST /api/approvals/policies/allow", s.handleAllowTool)
	mux.HandleFunc("GET /api/approvals/policies/tools", s.handleListPolicyTools)
}

// approvalPolicyItem is the JSON projection of one policy. `subject` is rendered by the same
// function the grants and the approval prompt use, so a policy reads like what it outranks.
type approvalPolicyItem struct {
	Tool    string `json:"tool"`
	Action  string `json:"action"`
	Subject string `json:"subject"`
	Policy  string `json:"policy"`
	SetAt   string `json:"set_at"`
	SetBy   string `json:"set_by,omitempty"`
}

func (s *Server) handleListApprovalPolicies(w http.ResponseWriter, r *http.Request) {
	writeOwnList(w, r, ownLister[approvalpolicies.Row](s.approvalPolicies), "tool policies not available", policyItem)
}

func policyItem(row approvalpolicies.Row) approvalPolicyItem {
	return approvalPolicyItem{
		Tool:    row.Tool,
		Action:  row.Action,
		Subject: row.Subject(),
		Policy:  string(row.Policy),
		SetAt:   row.SetAt.UTC().Format(time.RFC3339),
		SetBy:   row.SetBy,
	}
}

// handleSetApprovalPolicy records ask or deny for one subject. Either also revokes the standing
// "always" grants it suspends (approvalgrants.RevokeSuspended), AFTER the policy is written: the
// policy already outranks them in the gateway, so a failure between the writes leaves stale
// grants that change nothing while it stands, and the revoke keeps them from coming back when
// the policy is cleared.
func (s *Server) handleSetApprovalPolicy(w http.ResponseWriter, r *http.Request) {
	if s.approvalPolicies == nil {
		http.Error(w, "tool policies not available", http.StatusServiceUnavailable)
		return
	}
	body, ok := decodeApprovalSubject(w, r)
	if !ok {
		return
	}
	policy, err := approvalpolicies.ParsePolicy(body.Policy)
	if err != nil {
		writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_policy"})
		return
	}
	identityID := scopedIdentityID(r.Context())
	if err := s.approvalPolicies.Set(r.Context(), identityID, body.Tool, body.Action, policy, identityID); err != nil {
		if errors.Is(err, approvalpolicies.ErrInvalidPolicy) {
			writeJSONStatus(w, http.StatusBadRequest, map[string]string{"error": "invalid_policy"})
			return
		}
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	revokedGrant := false
	if s.approvalGrants != nil {
		revokedGrant, err = approvalgrants.RevokeSuspended(r.Context(), s.approvalGrants, identityID, body.Tool, body.Action)
		if err != nil {
			http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
			return
		}
	}
	writeJSON(w, map[string]bool{"set": true, "revoked_grant": revokedGrant})
}

func (s *Server) handleClearApprovalPolicy(w http.ResponseWriter, r *http.Request) {
	if s.approvalPolicies == nil {
		http.Error(w, "tool policies not available", http.StatusServiceUnavailable)
		return
	}
	removeApprovalSubject(w, r, "cleared", s.approvalPolicies.Clear)
}

// handleAllowTool makes one connector tool run alone for the authenticated principal: their rule on
// it goes, then the gateway records the "always" of an approval card where the tool would still ask
// (gateway.Allow). It answers what stands afterwards, which is not always what was asked. When the
// grant fails after the rule went, a tool that asks by nature still asks.
//
// Where the tool does not run alone after all, any "always" of theirs on it goes, one from before
// this request too: a policy set meanwhile in another tab won, the policies could not be read, or
// this profile reads no grant. Left behind, it would let the tool run alone once that is over.
func (s *Server) handleAllowTool(w http.ResponseWriter, r *http.Request) {
	if s.approvalPolicies == nil || s.approvalGrants == nil || s.policyTools == nil || s.toolStanding == nil {
		http.Error(w, "tool policies not available", http.StatusServiceUnavailable)
		return
	}
	body, ok := decodeApprovalSubject(w, r)
	if !ok {
		return
	}
	spec, ok := s.connectorToolSpec(body.Tool)
	if !ok || body.Action != "" {
		http.Error(w, "connector tool not found", http.StatusNotFound)
		return
	}
	ctx := scopedCtx(r.Context())
	identityID := scopedIdentityID(ctx)
	if _, err := s.approvalPolicies.Clear(ctx, identityID, spec.Name, ""); err != nil {
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	answer, err := s.toolStanding.Allow(ctx, spec)
	if err == nil && answer != gateway.StandingRuns {
		_, err = s.approvalGrants.Revoke(ctx, identityID, spec.Name, "")
	}
	if err != nil {
		http.Error(w, sanitizeErr(err), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]gateway.Standing{"answer": answer})
}
