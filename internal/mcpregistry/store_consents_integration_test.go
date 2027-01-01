//go:build db_integration

package mcpregistry

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/approvalgrants"
	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcpoauth"
	"github.com/chetto1983/aura/internal/testenv"
)

// Each person's answers live behind row-level security, so only a real engine proves that a removal
// reaches everybody's, and nobody's answers for another server.
func TestForgetConsentsReachesEverybodyAndOneServer(t *testing.T) {
	pool := registryPool(t)
	store := liveRegistryStore(t, pool)
	grants, err := mcpoauth.NewStore(pool, testenv.Require(t, "AURA_AUTHULA_SECRET"))
	if err != nil {
		t.Fatal(err)
	}
	approvals := approvalgrants.New(pool)
	people := []string{seedPerson(t, pool), seedPerson(t, pool)}
	for _, person := range people {
		ctx := identityctx.WithIdentityID(t.Context(), person)
		for _, server := range []string{"wiki", "wikipedia"} {
			if err := grants.Save(ctx, mcpoauth.Grant{ServerName: server, ResourceURL: "https://a.example/mcp", AccessToken: "t"}); err != nil {
				t.Fatal(err)
			}
			if err := approvals.Grant(ctx, person, server+"__ask", "", person, ""); err != nil {
				t.Fatal(err)
			}
			setPolicy(t, pool, person, server+"__read")
		}
	}

	if err := db.WithTx(t.Context(), pool, func(q *sqlc.Queries) error {
		return store.Tx(q).ForgetConsents(t.Context(), "wiki", "wiki__")
	}); err != nil {
		t.Fatalf("ForgetConsents: %v", err)
	}

	for _, person := range people {
		for server, want := range map[string]int{"wiki": 0, "wikipedia": 3} {
			if got := answers(t, pool, person, server); got != want {
				t.Errorf("%s has %d answers for %s, want %d", person, got, server, want)
			}
		}
	}
}

func seedPerson(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := pool.Exec(t.Context(), `INSERT INTO aura.identities (id, name, kind) VALUES ($1, $2, 'user')`, id, "forget-"+id); err != nil {
		t.Fatalf("seed identity: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM aura.identities WHERE id = $1`, id) })
	return id
}

func setPolicy(t *testing.T, pool *pgxpool.Pool, person, tool string) {
	t.Helper()
	id, err := db.ParseUUID("identity id", person)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.WithIdentityTx(t.Context(), pool, person, func(q *sqlc.Queries) error {
		return q.SetGatewayToolPolicy(t.Context(), sqlc.SetGatewayToolPolicyParams{IdentityID: id, Tool: tool, Policy: "deny"})
	}); err != nil {
		t.Fatalf("set policy: %v", err)
	}
}

// answers counts what person has on record for server, across the three tables.
func answers(t *testing.T, pool *pgxpool.Pool, person, server string) int {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := db.SetTxIdentity(t.Context(), tx, person); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM aura.identity_mcp_oauth WHERE server_name = $1)
		+ (SELECT count(*) FROM aura.gateway_approval_grants WHERE starts_with(tool, $1 || '__'))
		+ (SELECT count(*) FROM aura.gateway_tool_policies WHERE starts_with(tool, $1 || '__'))`, server).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
