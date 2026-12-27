// Package approvalgrants is the durable half of the gateway's approval scopes (PRD
// amendment #127): the per-identity "always approve this verb" rows an operator creates by
// picking the widest scope on an approval prompt or "on her own" on a connector's page. A row goes
// when they revoke it, in the cockpit or with `aura gateway grants`, or set an ask or deny policy
// over it (RevokeSuspended).
//
// Each consumer declares the narrow interface it needs over Store. Every method binds
// app.current_identity before touching the table, because aura.gateway_approval_grants carries
// the fail-closed RLS pair from migration 0099: a connection that has not said whose grants it
// means must see none.
package approvalgrants

import (
	"context"
	"fmt"
	"time"

	"github.com/chetto1983/aura/internal/db"
	"github.com/chetto1983/aura/internal/db/sqlc"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Store wraps a pgx pool; each method runs the generated Queries in an identity-bound transaction.
type Store struct {
	pool *pgxpool.Pool
}

// New builds a Store over an open pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Grant is one durable row: the identity has standing approval for tool+action. Title is the
// tool's declared title on the card that created it; "" for a grant made without one.
type Grant struct {
	Tool      string
	Action    string
	Title     string
	GrantedAt time.Time
	GrantedBy string
}

// Subject renders the grant the way the approval option named it. It is the SINGLE renderer
// — the gateway's own grant subject calls it — so the label an operator approved and the
// label they later revoke can never drift apart.
func (g Grant) Subject() string { return Subject(g.Tool, g.Action) }

// Subject renders a tool+action pair. An action-less tool is just its name; a multiplexed
// one is "tool verb", which is what the operator reads on the approval button.
func Subject(tool, action string) string {
	if action == "" {
		return tool
	}
	return tool + " " + action
}

// withIdentity runs fn with app.current_identity bound, satisfying the table's fail-closed
// policies.
func (s *Store) withIdentity(ctx context.Context, identityID string, fn func(*sqlc.Queries) error) error {
	return db.WithIdentityTx(ctx, s.pool, identityID, fn)
}

// Grant records a standing approval. It is idempotent (ON CONFLICT DO NOTHING), so an
// operator who picks "always" twice does not see an error the second time — they see the
// state they asked for, which is what they meant. An empty tool is refused: a grant with no
// subject would match nothing and reads, in a listing, like it matches everything. A second
// grant of the same subject keeps the first one's title.
func (s *Store) Grant(ctx context.Context, identityID, tool, action, title, grantedBy string) error {
	id, err := db.ParseUUID("identity id", identityID)
	if err != nil {
		return fmt.Errorf("grant approval: %w", err)
	}
	if tool == "" {
		return fmt.Errorf("grant approval: tool is required")
	}
	err = s.withIdentity(ctx, identityID, func(q *sqlc.Queries) error {
		return q.GrantGatewayApproval(ctx, sqlc.GrantGatewayApprovalParams{
			IdentityID: id,
			Tool:       tool,
			Action:     action,
			GrantedBy:  db.OptionalText(grantedBy),
			Title:      title,
		})
	})
	if err != nil {
		return fmt.Errorf("grant approval %q/%q for %s: %w", tool, action, identityID, err)
	}
	return nil
}

// Has reports whether the identity holds a standing approval for exactly this tool+action.
// It is an exact match on both coordinates by design: there is no wildcard row and no
// prefix rule, so a grant can never turn out to be wider than the label that created it.
func (s *Store) Has(ctx context.Context, identityID, tool, action string) (bool, error) {
	id, err := db.ParseUUID("identity id", identityID)
	if err != nil {
		return false, fmt.Errorf("has approval grant: %w", err)
	}
	var ok bool
	err = s.withIdentity(ctx, identityID, func(q *sqlc.Queries) error {
		var e error
		ok, e = q.HasGatewayApprovalGrant(ctx, sqlc.HasGatewayApprovalGrantParams{
			IdentityID: id,
			Tool:       tool,
			Action:     action,
		})
		return e
	})
	if err != nil {
		return false, fmt.Errorf("has approval grant %q/%q for %s: %w", tool, action, identityID, err)
	}
	return ok, nil
}

// List returns the identity's standing approvals, ordered by tool then action.
func (s *Store) List(ctx context.Context, identityID string) ([]Grant, error) {
	id, err := db.ParseUUID("identity id", identityID)
	if err != nil {
		return nil, fmt.Errorf("list approval grants: %w", err)
	}
	var rows []sqlc.AuraGatewayApprovalGrants
	err = s.withIdentity(ctx, identityID, func(q *sqlc.Queries) error {
		var e error
		rows, e = q.ListGatewayApprovalGrants(ctx, id)
		return e
	})
	if err != nil {
		return nil, fmt.Errorf("list approval grants for %s: %w", identityID, err)
	}
	out := make([]Grant, 0, len(rows))
	for _, r := range rows {
		out = append(out, Grant{
			Tool:      r.Tool,
			Action:    r.Action,
			Title:     r.Title,
			GrantedAt: r.GrantedAt.Time,
			GrantedBy: r.GrantedBy.String,
		})
	}
	return out, nil
}

// Revoke drops a standing approval and reports whether a row was actually removed, so the
// CLI can tell the operator "revoked" from "there was nothing there" instead of printing
// success over a typo.
func (s *Store) Revoke(ctx context.Context, identityID, tool, action string) (bool, error) {
	id, err := db.ParseUUID("identity id", identityID)
	if err != nil {
		return false, fmt.Errorf("revoke approval grant: %w", err)
	}
	var affected int64
	err = s.withIdentity(ctx, identityID, func(q *sqlc.Queries) error {
		var e error
		affected, e = q.RevokeGatewayApprovalGrant(ctx, sqlc.RevokeGatewayApprovalGrantParams{
			IdentityID: id,
			Tool:       tool,
			Action:     action,
		})
		return e
	})
	if err != nil {
		return false, fmt.Errorf("revoke approval grant %q/%q for %s: %w", tool, action, identityID, err)
	}
	return affected > 0, nil
}

// suspendable is the part of a grant store RevokeSuspended reads and writes; *Store satisfies it,
// and so does each caller's own narrow seam.
type suspendable interface {
	List(ctx context.Context, identityID string) ([]Grant, error)
	Revoke(ctx context.Context, identityID, tool, action string) (bool, error)
}

// RevokeSuspended drops the grants a policy on (tool, action), ask or deny, suspends and reports
// whether any went: the subject's own, and for a policy on the whole tool every grant of that tool,
// which covers the command a shell "always" carries as its action (the gateway's canStand reads the
// tool-wide policy for it). The cockpit's policy route and `aura gateway policy set` both call it
// after the policy is written, so a cleared policy does not bring the grants back.
func RevokeSuspended(ctx context.Context, store suspendable, identityID, tool, action string) (bool, error) {
	revoked, err := store.Revoke(ctx, identityID, tool, action)
	if err != nil || action != "" {
		return revoked, err
	}
	grants, err := store.List(ctx, identityID)
	if err != nil {
		return revoked, err
	}
	for _, g := range grants {
		if g.Tool != tool || g.Action == "" {
			continue
		}
		removed, err := store.Revoke(ctx, identityID, g.Tool, g.Action)
		if err != nil {
			return revoked, err
		}
		revoked = revoked || removed
	}
	return revoked, nil
}
