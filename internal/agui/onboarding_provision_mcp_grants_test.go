package agui

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
)

type recordingGrants struct {
	mu  sync.Mutex
	ids []string
	err error
}

func (g *recordingGrants) EnsureIdentity(_ context.Context, identityID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ids = append(g.ids, identityID)
	return g.err
}

func grantsSagaService(t *testing.T, leg *fakeAuraLeg, grants FirstPartyGrantProvisioner) (*onboardingService, string) {
	t.Helper()
	svc, tok := sagaService(t, &fakeAuthula{}, leg, &fakeTelegram{}, []string{"identity.create"})
	svc.grants = grants
	return svc, tok
}

// A new identity's sidecar grants are minted when it is created, not on the keeper's next pass.
func TestProvisionMintsTheNewIdentitysFirstPartyGrants(t *testing.T) {
	grants := &recordingGrants{}
	svc, tok := grantsSagaService(t, &fakeAuraLeg{}, grants)
	resp, err := svc.Provision(context.Background(), "creator-1", tok, provReq(nil))
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if !slices.Equal(grants.ids, []string{resp.IdentityID}) {
		t.Fatalf("grants minted for %v, want exactly the new identity %s", grants.ids, resp.IdentityID)
	}
}

// A grant that cannot be minted leaves a usable identity: the keeper mints it on its next pass.
func TestProvisionAGrantFailureKeepsTheIdentity(t *testing.T) {
	leg := &fakeAuraLeg{}
	svc, tok := grantsSagaService(t, leg, &recordingGrants{err: errors.New("authorization server down")})
	resp, err := svc.Provision(context.Background(), "creator-1", tok, provReq(nil))
	if err != nil || resp.IdentityID == "" {
		t.Fatalf("Provision = %+v, %v; a grant failure must not undo the identity", resp, err)
	}
	if leg.liveIdentities() != 1 || leg.auditCount() != 1 {
		t.Fatalf("identities=%d audit=%d, want the committed identity", leg.liveIdentities(), leg.auditCount())
	}
}

// A saga that rolls back mints nothing: a grant for an identity that does not exist is a live
// token nobody uses.
func TestProvisionARolledBackSagaMintsNoGrant(t *testing.T) {
	grants := &recordingGrants{}
	svc, tok := grantsSagaService(t, &fakeAuraLeg{auditErr: errors.New("audit down")}, grants)
	if _, err := svc.Provision(context.Background(), "creator-1", tok, provReq(nil)); err == nil {
		t.Fatal("want the audit failure to fail the provision")
	}
	if len(grants.ids) != 0 {
		t.Fatalf("grants minted for %v by a rolled-back saga", grants.ids)
	}
}

// With no authorization server there is nothing to mint, and provisioning still works.
func TestProvisionWithoutAGrantProvisioner(t *testing.T) {
	svc, tok := grantsSagaService(t, &fakeAuraLeg{}, nil)
	if _, err := svc.Provision(context.Background(), "creator-1", tok, provReq(nil)); err != nil {
		t.Fatalf("Provision with no grant provisioner: %v", err)
	}
}
