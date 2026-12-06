package mcptools

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
)

// fakeAdmins answers from a map read at each call, so a test can withdraw a role between calls.
type fakeAdmins struct {
	admin map[string]bool
	err   error
	asked []string
}

func (f *fakeAdmins) HasCapability(_ context.Context, identityID, capability string) (bool, error) {
	f.asked = append(f.asked, capability)
	return f.admin[identityID], f.err
}

func asIdentity(id string) context.Context {
	return identityctx.WithIdentityID(tools.WithRequestID(context.Background(), "turn-crm"), id)
}

func TestCRMMountSendsTheCallersRoleOnEachCall(t *testing.T) {
	admins := &fakeAdmins{admin: map[string]bool{"operator": true}}
	options := mcp.SessionOptions{}
	configureIdentityScopedHeaders(&options, bridgePolicy{identityScoped: true, recipeSource: mcp.SourceRecipeCRM}, admins)
	if options.HeaderFunc == nil {
		t.Fatal("the CRM mount has no HeaderFunc")
	}

	operator := options.HeaderFunc(asIdentity("operator"))
	if operator[crmRoleHeader] != crmRoleAdmin {
		t.Fatalf("the administrator was sent %v", operator)
	}
	if operator[actorRunIDHeader] != "turn-crm" {
		t.Fatalf("the CRM lost the actor headers: %v", operator)
	}
	if got := options.HeaderFunc(asIdentity("carla"))[crmRoleHeader]; got != crmRoleMember {
		t.Fatalf("a member was sent %q", got)
	}

	admins.admin["carla"] = true
	if got := options.HeaderFunc(asIdentity("carla"))[crmRoleHeader]; got != crmRoleAdmin {
		t.Fatalf("a role given in Aura was sent as %q on the next call", got)
	}
	delete(admins.admin, "carla")
	if got := options.HeaderFunc(asIdentity("carla"))[crmRoleHeader]; got != crmRoleMember {
		t.Fatalf("a role withdrawn in Aura was sent as %q on the next call", got)
	}
	for _, capability := range admins.asked {
		if capability != identity.CapIdentityCreate {
			t.Fatalf("asked for %q, want the administrator's %q", capability, identity.CapIdentityCreate)
		}
	}
}

func TestCRMRoleFailsClosedToMember(t *testing.T) {
	failing := &fakeAdmins{admin: map[string]bool{"operator": true}, err: errors.New("database down")}
	for name, tc := range map[string]struct {
		ctx    context.Context
		admins Administrators
	}{
		"a failed lookup":   {asIdentity("operator"), failing},
		"no identity":       {context.Background(), &fakeAdmins{admin: map[string]bool{"": true}}},
		"no administrators": {asIdentity("operator"), nil},
	} {
		if got := crmRole(tc.ctx, tc.admins); got != crmRoleMember {
			t.Errorf("%s: %q, want member", name, got)
		}
	}
}

// Only the team CRM hears the role: another identity-scoped server, a third party's OAuth server
// among them, is not told who administers Aura.
func TestOnlyTheCRMHearsTheRole(t *testing.T) {
	admins := &fakeAdmins{admin: map[string]bool{"operator": true}}
	for name, policy := range map[string]bridgePolicy{
		"memory":             {identityScoped: true, recipeSource: mcp.SourceRecipeMemory},
		"a third party":      {identityScoped: true},
		"not identity-bound": {recipeSource: mcp.SourceRecipeCRM},
	} {
		options := mcp.SessionOptions{}
		configureIdentityScopedHeaders(&options, policy, admins)
		if options.HeaderFunc == nil {
			continue
		}
		if got, ok := options.HeaderFunc(asIdentity("operator"))[crmRoleHeader]; ok {
			t.Errorf("%s was sent the role %q", name, got)
		}
	}
}

func TestCRMUpsertSendsTheCallersRole(t *testing.T) {
	var seen []*http.Request
	var bodies []map[string]any
	srv := relaticleUpsert(t, http.StatusCreated, `{"data":{"id":"x"}}`, &seen, &bodies)
	u := NewCRMUpserter(srv.URL, "crm", &fakeCRMTokens{token: "t"}, &fakeAdmins{admin: map[string]bool{"operator": true}})
	for _, id := range []string{"operator", "carla"} {
		if _, err := u.Upsert(asIdentity(id), "companies", "acme.it", map[string]any{"name": "Acme"}); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	if seen[0].Header.Get(crmRoleHeader) != crmRoleAdmin || seen[1].Header.Get(crmRoleHeader) != crmRoleMember {
		t.Fatalf("roles sent: %q, %q", seen[0].Header.Get(crmRoleHeader), seen[1].Header.Get(crmRoleHeader))
	}
}
