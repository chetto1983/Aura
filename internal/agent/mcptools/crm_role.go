package mcptools

import (
	"context"
	"log/slog"
	"maps"

	"github.com/chetto1983/aura/internal/identity"
	"github.com/chetto1983/aura/internal/identityctx"
)

// crmRoleHeader carries the caller's role to the team CRM, whose guard seats it as Relaticle's
// Admin or Member on that call (docker/aura-crm/overlay/app/Auth/AuraUserResolver.php). It is read
// per request, as LibreChat resolves {{LIBRECHAT_USER_ROLE}} per request
// (packages/api/src/utils/env.ts), and never put in the token, which lives 12 hours: a role
// withdrawn in Aura holds from the next call (prd.md §13, 2026-12-06).
const crmRoleHeader = "X-Aura-Identity-Role"

const (
	crmRoleAdmin  = "admin"
	crmRoleMember = "member"
)

// Administrators answers whether an identity is one of Aura's administrators: *identity.Store.
type Administrators interface {
	HasCapability(ctx context.Context, identityID, capability string) (bool, error)
}

// crmRole is the CRM role of the identity in ctx: admin for an Aura administrator (the
// identity.create holder, as callerIsAdmin reads it), member otherwise. A failed lookup, or no
// identity, is member.
func crmRole(ctx context.Context, admins Administrators) string {
	id := identityctx.IdentityID(ctx)
	if admins == nil || id == "" {
		return crmRoleMember
	}
	admin, err := admins.HasCapability(ctx, id, identity.CapIdentityCreate)
	if err != nil {
		slog.WarnContext(ctx, "crm role lookup failed; seated as member", "identity", id, "err", err)
		return crmRoleMember
	}
	if admin {
		return crmRoleAdmin
	}
	return crmRoleMember
}

// crmHeaderFunc is the CRM mount's per-request header function: the memory surface's headers
// every identity-scoped mount sends, and the caller's role.
func crmHeaderFunc(admins Administrators) func(context.Context) map[string]string {
	return func(ctx context.Context) map[string]string {
		headers := map[string]string{crmRoleHeader: crmRole(ctx, admins)}
		maps.Copy(headers, memoryHeaderFunc(ctx))
		return headers
	}
}
