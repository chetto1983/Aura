package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chetto1983/aura/internal/config"
	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
	"github.com/chetto1983/aura/internal/mcp"
	mcpmanager "github.com/chetto1983/aura/internal/mcp/manager"
	"github.com/chetto1983/aura/internal/mcpoauth"
)

// mcp_mount_owner.go picks the identity a server is mounted as when no request names one.

// mcpOwnerContext binds an identity that authorized this server so the post-listener
// reconnect can discover its tool schema with a stored grant. A box-runtime server has no
// grant but needs a box to read its tools in, so it gets boxDiscoveryIdentity.
//
// It is a no-op for everything else: a server with no OAuth, a deployment with no pool or no
// secret, and a server of Aura's own nobody holds a grant for all return ctx unchanged. So is a
// lookup that fails, which boot logs and then treats as no owner.
func mcpOwnerContext(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, name string, server mcp.ManagedServer) context.Context {
	owned, err := resolveMCPOwner(ctx, cfg, pool, name, server)
	if err != nil {
		slog.Warn("mcp oauth: could not resolve the grant owner", "server", name, "err", err)
		return ctx
	}
	return owned
}

// resolveMCPOwner is mcpOwnerContext that reports a failed lookup instead, so the late mount
// can tell a Postgres outage, worth another try, from a server with no owner.
func resolveMCPOwner(ctx context.Context, cfg *config.Config, pool *pgxpool.Pool, name string, server mcp.ManagedServer) (context.Context, error) {
	if mcp.IsBoxRuntime(server) {
		return identityctx.WithIdentityID(ctx, boxDiscoveryIdentity(ctx, pool)), nil
	}
	if pool == nil || strings.TrimSpace(cfg.AuthulaSecret) == "" {
		return ctx, nil
	}
	settings, err := mcp.OAuthSettingsFromEnv(server.Env)
	if err != nil || !mcp.UsesOAuth(server, settings) {
		return ctx, nil
	}
	store, err := mcpoauth.NewStore(pool, cfg.AuthulaSecret)
	if err != nil {
		return ctx, fmt.Errorf("open the grant store: %w", err)
	}

	identities, err := identity.New(pool).ListIdentities(ctx)
	if err != nil {
		return ctx, fmt.Errorf("list identities: %w", err)
	}
	candidates := make([]string, 0, len(identities))
	for _, id := range identities {
		if !id.Deactivated {
			candidates = append(candidates, id.ID)
		}
	}
	return mcpMountOwner(ctx, store, name, server, candidates)
}

type withoutGrantContextKey struct{}

// mountsWithoutGrant reports whether ctx mounts a server nobody holds a grant for.
func mountsWithoutGrant(ctx context.Context) bool {
	without, _ := ctx.Value(withoutGrantContextKey{}).(bool)
	return without
}

// mcpMountOwner binds to ctx the identity a server that may want a consent is mounted as.
//
// Only the server knows whether it wants one: a server with no login, or with its key in a
// header, never gets a grant. So a server nobody holds a grant for is mounted as its first enable
// mounted it, with its stored headers alone, as the first person: a session needs an owner, and
// this one has no grant that could go with it. Aura's own servers are left out, because each
// person is given a grant for them.
func mcpMountOwner(ctx context.Context, store mcpGrantOwnerStore, name string, server mcp.ManagedServer, candidates []string) (context.Context, error) {
	owner, err := mcpGrantOwner(ctx, store, name, server, candidates)
	if errors.Is(err, mcpoauth.ErrNoGrant) {
		if mcpmanager.FirstPartyRecipe(server) || len(candidates) == 0 {
			return ctx, nil
		}
		return identityctx.WithIdentityID(context.WithValue(ctx, withoutGrantContextKey{}, true), candidates[0]), nil
	}
	if err != nil {
		return ctx, err
	}
	// Only the identity is bound here; the credentials come from runtimeMCPOAuth, which
	// every session-opening path shares. And the identity is bound only once an owner is
	// KNOWN: the grant store refuses an identity-less context by design, so a context
	// carrying somebody arbitrary — or a store handed out with nobody at all — turns every
	// internal sidecar's mount into "no identity on context". Measured 2026-08-24, when
	// calendar spent 40 retries on it for a server that has no authorization to do.
	slog.Info("mcp oauth: mounting with a stored grant", "server", name, "identity", owner)
	return identityctx.WithIdentityID(ctx, owner), nil
}

// mcpGrantOwnerStore is the grant store narrowed to the two owner lookups, so the
// first-party branch below is provable without a live Postgres.
type mcpGrantOwnerStore interface {
	OwnerOf(ctx context.Context, serverName string, candidates []string) (string, error)
	OwnersOf(ctx context.Context, serverName string, candidates []string) ([]string, error)
}

// mcpGrantOwner picks the identity whose stored grant opens this server's process-wide
// mount.
//
// For anything Aura does not own, that identity must be unique: OwnerOf refuses two
// owners rather than hand one person's tools the other person's token.
//
// For Aura's OWN sidecars every identity is meant to hold a grant — the token subject IS
// the memory/mail/WhatsApp tenant — and the boot mount only reads the tool SCHEMA,
// which is the same for all of them. Each caller's tools then run on that caller's own
// session (identitySessionPool), and IdentityBindingMiddleware rejects a call arriving on
// somebody else's. So the pick here is deliberately the FIRST candidate: ListIdentities
// orders by created_at, so it is the deployment's oldest identity, and it is stable
// across boots. Without this, enrolling a second person would silently unmount memory,
// mail and WhatsApp for everyone — the same "not mounted" failure this whole path
// exists to prevent.
func mcpGrantOwner(ctx context.Context, store mcpGrantOwnerStore, name string, server mcp.ManagedServer, candidates []string) (string, error) {
	if !mcpmanager.FirstPartyRecipe(server) {
		return store.OwnerOf(ctx, name, candidates)
	}
	owners, err := store.OwnersOf(ctx, name, candidates)
	if err != nil {
		return "", err
	}
	return owners[0], nil
}

// boxDiscoveryIdentity picks the box a box-runtime server's tools are listed in at mount. The
// tool list comes from the box image and is the same in every box; the operator's box is used
// so no box is created for nobody in particular. Each identity's calls still start their own
// process in their own box. A multi-user deployment has no single operator and uses the first
// active identity; without a database, the router's own no-principal identity.
func boxDiscoveryIdentity(ctx context.Context, pool *pgxpool.Pool) string {
	if pool == nil {
		return identityctx.LocalOperatorIdentity
	}
	if id, err := identityctx.OperatorIdentity(ctx, pool); err == nil {
		return id
	}
	identities, err := identity.New(pool).ListIdentities(ctx)
	if err == nil {
		for _, id := range identities {
			if !id.Deactivated {
				return id.ID
			}
		}
	}
	return identityctx.LocalOperatorIdentity
}
