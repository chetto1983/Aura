//go:build db_integration

// The person's choice on a tool, over HTTP, on the real rules, grants and ledger, as the gateway
// that decides the agent's calls then reads it. Run via:
//
//	go test -tags db_integration -race ./internal/agui -run TestAllowToolReachesTheGateway -count=1
package agui

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/agent/tools"
	"github.com/chetto1983/aura/internal/approvalgrants"
	"github.com/chetto1983/aura/internal/approvalpolicies"
	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/gateway"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/toolinvocations"
)

// storedPolicies is the daemon's adapter from the rules' store to the gateway (cmd/aura).
type storedPolicies struct{ *approvalpolicies.Store }

func (s storedPolicies) Get(ctx context.Context, identityID, tool, action string) (gateway.Policy, bool, error) {
	policy, ok, err := s.Store.Get(ctx, identityID, tool, action)
	return gateway.Policy(policy), ok, err
}

func seedPerson(t *testing.T, pool *pgxpool.Pool) (person, conversation string) {
	t.Helper()
	person = uuid.NewString()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user')`, person, "allow-"+person[:8]); err != nil {
		t.Fatalf("seed identity: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM aura.identities WHERE id = $1`, person)
	})
	return person, seedConversationForIdentity(t, pool, person)
}

func TestAllowToolReachesTheGateway(t *testing.T) {
	pool := migratedPool(t)
	policies, grants := approvalpolicies.New(pool), approvalgrants.New(pool)
	gw := gateway.New(config.ProfileSingleUserHardened, toolinvocations.New(pool))
	gw.SetPolicyStore(storedPolicies{policies})
	gw.SetGrantStore(grants)
	s := NewServer(nil, nil, ServerConfig{})
	s.SetApprovalPolicyStore(policies)
	s.SetApprovalGrantStore(grants)
	s.SetPolicyTools(registeredTools(mailTools()))
	s.SetToolStanding(gw)

	send := tools.Spec(mailTools()[0].(specTool))
	person, conversation := seedPerson(t, pool)
	other, otherConversation := seedPerson(t, pool)
	decide := func(who, where string) gateway.Verdict {
		t.Helper()
		ctx := gateway.WithResponder(identityctx.WithIdentityID(context.Background(), who))
		verdict, err := gw.Decide(ctx, send, json.RawMessage(`{"to":"anna"}`),
			gateway.ReservationKey{ConversationID: where, RequestID: uuid.NewString(), ToolCallID: uuid.NewString()})
		if err != nil {
			t.Fatalf("Decide: %v", err)
		}
		return verdict
	}
	asks := func(when, who, where string) {
		t.Helper()
		if v := decide(who, where); v.Decision != gateway.Deny || v.RefusalCode != gateway.RefusalNotParked {
			t.Fatalf("%s: verdict = %+v, want a call that waits for its card", when, v)
		}
	}
	rows := func(who string) (policy, always int) {
		t.Helper()
		rules, err := policies.List(context.Background(), who)
		if err != nil {
			t.Fatal(err)
		}
		held, err := grants.List(context.Background(), who)
		if err != nil {
			t.Fatal(err)
		}
		for _, grant := range held {
			if grant.Tool != send.Name || grant.Title != send.Title || grant.GrantedBy != who {
				t.Errorf("grant = %+v, want the person's own on the tool, with its title", grant)
			}
		}
		return len(rules), len(held)
	}
	set := func(who, policy string) {
		t.Helper()
		rec := policyRequest(t, s, http.MethodPut, "/api/approvals/policies", `{"tool":"`+send.Name+`","policy":"`+policy+`"}`, who)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT %s = %d %s", policy, rec.Code, rec.Body)
		}
	}

	set(person, "ask")
	set(other, "ask")
	asks("asked first", person, conversation)

	wantAnswer(t, allowTool(t, s, person, send.Name), gateway.StandingRuns)
	if v := decide(person, conversation); v.Decision != gateway.Allow || v.Scope != gateway.ScopeAlways || v.OperatorID != person {
		t.Fatalf("on her own: verdict = %+v, want it to run by the person's always", v)
	}
	if policy, always := rows(person); policy != 0 || always != 1 {
		t.Fatalf("on her own: %d rules and %d grants, want one grant", policy, always)
	}
	asks("the other person", other, otherConversation)
	if policy, always := rows(other); policy != 1 || always != 0 {
		t.Fatalf("the other person: %d rules and %d grants, want their own ask", policy, always)
	}

	set(person, "ask")
	asks("asked first again", person, conversation)
	if policy, always := rows(person); policy != 1 || always != 0 {
		t.Fatalf("asked first again: %d rules and %d grants, want the ask alone", policy, always)
	}

	set(person, "deny")
	if v := decide(person, conversation); v.RefusalCode != gateway.RefusalPolicy {
		t.Fatalf("never: verdict = %+v, want it refused by the rule", v)
	}
	wantAnswer(t, allowTool(t, s, person, send.Name), gateway.StandingRuns)
	if v := decide(person, conversation); v.Decision != gateway.Allow {
		t.Fatalf("on her own after never: verdict = %+v", v)
	}

	// "Never" over an "always", then the rule removed: she asks, and does not go back to running it.
	wantAnswer(t, allowTool(t, s, other, send.Name), gateway.StandingRuns)
	set(person, "deny")
	rec := policyRequest(t, s, http.MethodPost, "/api/approvals/policies/clear", `{"tool":"`+send.Name+`"}`, person)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear = %d %s", rec.Code, rec.Body)
	}
	asks("never, then no rule", person, conversation)
	if policy, always := rows(person); policy != 0 || always != 0 {
		t.Fatalf("never, then no rule: %d rules and %d grants, want neither", policy, always)
	}
	if v := decide(other, otherConversation); v.Decision != gateway.Allow || v.Scope != gateway.ScopeAlways {
		t.Fatalf("the other person's always: verdict = %+v, want it untouched", v)
	}
}
