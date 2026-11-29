// approvals.go holds GatewayApprovals, the in-memory ScopeSession grants (amendment #127):
// "this verb, for the rest of this conversation". The operator grants one on the accept of a
// parked call (RecordGrant), and gatedNeed reads it before a call is parked. It is keyed on the
// conversation and the grant subject, never on an args fingerprint, because a session grant
// must survive the argument change of the next call. It is deliberately in memory: a restart
// loses it, and the operator is asked again, which is the fail-closed direction.
package gateway

import (
	"strings"
	"sync"
)

// GatewayApprovals stores the session grants, guarded by one mutex. It is nil-receiver-safe.
type GatewayApprovals struct {
	mu       sync.Mutex
	sessions map[string]ResolvedApproval
}

// NewGatewayApprovals builds an empty ledger.
func NewGatewayApprovals() *GatewayApprovals {
	return &GatewayApprovals{sessions: map[string]ResolvedApproval{}}
}

// GrantSession records a ScopeSession grant for (convID, subject) in place. The Gateway calls
// it on TWO paths: an operator who chose "for this conversation", and an operator who chose
// "always" on a deployment that cannot persist one. Nil-receiver-safe.
func (a *GatewayApprovals) GrantSession(convID string, subject grantSubject, r ResolvedApproval) {
	if a == nil || convID == "" || subject.Tool == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sessions == nil {
		a.sessions = map[string]ResolvedApproval{}
	}
	a.sessions[gatewaySessionKey(convID, subject)] = r
}

// SessionGrant reports the operator's ScopeSession grant for (convID, subject), if one is
// live. Reading it does not spend it. Nil-receiver-safe.
func (a *GatewayApprovals) SessionGrant(convID string, subject grantSubject) (ResolvedApproval, bool) {
	if a == nil || convID == "" || subject.Tool == "" {
		return ResolvedApproval{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	r, ok := a.sessions[gatewaySessionKey(convID, subject)]
	return r, ok
}

// Evict drops every session grant of a conversation (SessionEvictor parity, R-41). A session
// grant is scoped to the conversation by definition, so eviction is its expiry. An unknown
// convID is a no-op; nil-receiver-safe.
func (a *GatewayApprovals) Evict(convID string) {
	if a == nil || convID == "" {
		return
	}
	prefix := convID + "\x00"
	a.mu.Lock()
	defer a.mu.Unlock()
	for k := range a.sessions {
		if strings.HasPrefix(k, prefix) {
			delete(a.sessions, k)
		}
	}
}

// gatewaySessionKey binds a ScopeSession grant to conversation + tool + multiplexed action,
// with no args fingerprint: the grant is on the verb, not on one set of arguments.
func gatewaySessionKey(convID string, subject grantSubject) string {
	return convID + "\x00" + subject.Tool + "\x00" + subject.Action
}
