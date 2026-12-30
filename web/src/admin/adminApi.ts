// adminApi.ts is the MUSR-01 (D-03/D-26/D-28) admin/user-distinction data layer over the
// Phase-36 backend routes (internal/agui/audit_api.go) plus Phase 2's identity-removal and
// per-identity credit routes (internal/agui/deprovision_route.go, internal/agui/credit_api.go).
// All calls are credentials: 'same-origin' via the shared getJSON/postJSON helpers — the SPA is
// served by the very binary exposing the routes, behind the RequireAuth whole-origin gate.
//
// Gate asymmetry (D-01/D-02/RBAC-06, Phase 2): the four original /api/admin/* routes are still
// RequireCapability(governance.write)-gated server-side, but every identity now holds
// governance.write — that gate no longer distinguishes an admin from a member on THOSE routes.
// The routes that still do are the two this file adds: DELETE /api/admin/identities/{id}
// (RequireCapability(identity.delete)) and the identity-creation leg of onboarding
// (RequireCapability(identity.create)). A non-admin fetch to either fails closed server-side
// regardless of what the SPA renders; the SPA's own isAdmin hide (useAdmin.ts) is cosmetic.

import { getJSON, httpErrorFrom, postJSON } from '../api/json';

/** The two capabilities identity.Administrative() grants at bootstrap and nowhere else
 * (D-02/RBAC-06) — mint/remove an identity, set its credit. These are what useAdmin.ts's
 * isAdmin now derives from. */
export const IDENTITY_CREATE = 'identity.create';
export const IDENTITY_DELETE = 'identity.delete';

/**
 * GET /api/me — the caller's own principal + capability set (self-scoped).
 * context_window is the active model's total context window (tokens, llm.Config.
 * ContextWindow) the context figures are measured against instead of the DeepSeek-V4 1M default
 * (footerMetrics.DEFAULT_CONTEXT_WINDOW); 0/absent means the daemon hasn't wired it.
 */
export interface MeResponse {
  readonly identity_id: string;
  /** The identity's own name (an email for a human identity) — the same value the roster
   * renders. CRED-05's turn refusal names the identity it refused and has no other source:
   * authentication is external, so the SPA never sees the login email. Empty when the server
   * could not resolve it; a caller must not interpolate a blank into copy. */
  readonly name?: string;
  readonly capabilities: readonly string[];
  readonly context_window?: number;
  /** The sellable modules that are on, by name. Absent from a daemon that predates them. */
  readonly modules?: readonly string[];
  /** The deployment profile's Strict(): false under dev and local_trusted, where the gateway
   * applies neither tool policies nor standing approvals. Absent from a daemon that predates it. */
  readonly policies_enforced?: boolean;
  /** Whether the gateway reads standing approvals: true only under single_user_hardened. Under
   * server_production the policies apply but a gated call is refused before any grant is read.
   * Absent from a daemon that predates it. */
  readonly grants_applied?: boolean;
  /** Whether the signed-in account has two-step sign-in on. The server answers 503 rather than
   * a false it could not read. */
  readonly totp_enabled?: boolean;
  /** The account still carries the admin-set password it was created with. */
  readonly password_change_required?: boolean;
}

/** One row of GET /api/admin/identities — an identity + its current grants. */
export interface AdminIdentity {
  readonly id: string;
  readonly name: string;
  readonly kind: string;
  readonly capabilities: readonly string[];
}

/** One normalized event of GET /api/admin/audit — the D-28 per-user activity feed. */
export interface AuditEvent {
  readonly source: string;
  readonly action: string;
  readonly target: string;
  readonly detail?: string;
  /** Tool-leg pairing key (tool_call_id); absent on mcp/skill/share legs. */
  readonly correlation?: string;
  /** Tool-leg persisted duration (end rows); absent/0 elsewhere. */
  readonly duration_ms?: number;
  readonly created_at: string;
}

export interface AuditPage {
  readonly events: readonly AuditEvent[];
  readonly limit: number;
  readonly offset: number;
}

/**
 * hasCapability is an exact-match membership check — no wildcard branch. The backend stopped
 * expanding the '*' wildcard in plan 02-01 (D-01); a client that still expanded it here would
 * grant itself capabilities the server refuses, showing an action the server then rejects,
 * which is worse than not showing it at all. The SPA uses this to gate admin surfaces — a
 * cosmetic hide layered over the authoritative server-side RequireCapability gate.
 */
export function hasCapability(capabilities: readonly string[], capability: string): boolean {
  return capabilities.includes(capability);
}

export function fetchMe(): Promise<MeResponse> {
  return getJSON<MeResponse>('/api/me');
}

export async function fetchAdminIdentities(): Promise<readonly AdminIdentity[]> {
  const res = await getJSON<{ identities?: readonly AdminIdentity[] }>('/api/admin/identities');
  return res.identities ?? [];
}

export function fetchAudit(identityId: string, limit: number, offset: number): Promise<AuditPage> {
  const query = new URLSearchParams({
    identity: identityId,
    limit: String(limit),
    offset: String(offset),
  });
  return getJSON<AuditPage>(`/api/admin/audit?${query.toString()}`);
}

/**
 * GET /api/admin/identities/{id}/credit response (CRED-03/CRED-06,
 * internal/agui/credit_api.go). `cap` arrives as a plain JSON number (the server's USDCap
 * marshals a fixed two-decimal token, but JSON has no fixed-decimal number type, so the wire
 * value loses its trailing zero the moment a JS number parses it — callers must re-apply
 * .toFixed(2) themselves). `spend`/`remaining` are FULL ledger precision, deliberately not
 * rounded to cents (migration 0124, aura.cache_metrics.cost_usd numeric(24,12)) — a caller
 * that rounds a sub-cent spend to "0.00" reintroduces the exact defect that migration fixed.
 * The shape does not depend on the chat route: the identity's key bills image and video
 * generation on OpenRouter even while the chat runs on a local server.
 */
export interface CreditRecord {
  readonly identity_id: string;
  readonly unlimited?: false;
  readonly cap: number;
  readonly reset_interval: string;
  readonly spend: number;
  readonly remaining: number;
  readonly percent_used: number;
}

/** A key with no spending limit (an administrator's own): no cap, so no remaining and no
 * percentage either — the server sends null for all three rather than a zero that would read
 * as exhausted. */
export interface CreditUnlimited {
  readonly identity_id: string;
  readonly unlimited: true;
  readonly cap: null;
  readonly reset_interval: string;
  readonly spend: number;
  readonly remaining: null;
  readonly percent_used: null;
}

/** A 409 from the credit route: the identity has no OpenRouter key yet. `cause` is the daemon's
 * code for why (credit_api.go's noKeyCause): management_key_unset, minting_unavailable or
 * not_minted. */
export interface CreditNoKey {
  readonly identity_id: string;
  readonly no_key: true;
  readonly cause: string;
}

export type CreditResponse = CreditRecord | CreditUnlimited | CreditNoKey;

/** POST /api/admin/identities/{id}/credit body — either field may be omitted to leave it
 * unchanged (server-side nil-means-unchanged convention, credit_api.go's creditSetRequest). */
export interface CreditSetPatch {
  readonly cap?: string;
  readonly reset_interval?: string;
}

/** POST .../credit response — the APPLIED cap (server-rounded HALF-UP to cents), never the
 * raw typed value. A caller that displays the request body instead of this response would
 * show 5.126 when the provider and the store both hold 5.13. */
export interface CreditSetResult {
  readonly identity_id: string;
  /** null only when the request cleared the cap (clear_cap), which leaves the key unlimited. */
  readonly cap: number | null;
  readonly unlimited: boolean;
  readonly reset_interval: string;
  readonly store_applied: boolean;
  readonly provider_applied: boolean;
}

/** GET .../credit. A 409 is the identity having no key yet, a state the Credit panel explains,
 * so it resolves to CreditNoKey with the daemon's cause instead of throwing. */
export async function fetchIdentityCredit(identityId: string): Promise<CreditResponse> {
  const res = await fetch(`/api/admin/identities/${encodeURIComponent(identityId)}/credit`, {
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
  });
  if (res.status === 409) {
    const body = (await res.json().catch(() => ({}))) as { readonly cause?: unknown };
    return {
      identity_id: identityId,
      no_key: true,
      cause: typeof body.cause === 'string' ? body.cause : '',
    };
  }
  if (!res.ok) throw await httpErrorFrom(res);
  return (await res.json()) as CreditResponse;
}

export function setIdentityCredit(
  identityId: string,
  patch: CreditSetPatch,
): Promise<CreditSetResult> {
  return postJSON<CreditSetResult>(
    `/api/admin/identities/${encodeURIComponent(identityId)}/credit`,
    patch,
  );
}

/** DELETE /api/admin/identities/{id} response (RBAC-05, internal/agui/deprovision_route.go).
 * The teardown runs synchronously — a 200 means every plane converged (deactivate + full
 * purge); there is no accepted-with-status shape to poll. */
export interface RemoveIdentityResult {
  readonly identity_id: string;
  readonly status: string;
}

/**
 * DELETE /api/admin/identities/{id} — removes an identity across every plane (RBAC-05).
 * Uses httpErrorFrom (not a bare Error) so a 403 (identity.ErrLastAdministrator, "the last
 * administrative identity cannot remove or deactivate itself") surfaces its own server-given
 * reason rather than a bare "HTTP 403" — the roster disables this control unconditionally for
 * the admin's own row (D-03), so this path is a defensive backstop, not the normal case.
 */
export async function removeIdentity(identityId: string): Promise<RemoveIdentityResult> {
  const res = await fetch(`/api/admin/identities/${encodeURIComponent(identityId)}`, {
    method: 'DELETE',
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
  });
  if (!res.ok) {
    throw await httpErrorFrom(res);
  }
  return (await res.json()) as RemoveIdentityResult;
}

/**
 * GET /api/admin/spend/overview response (RBAC-11/CRED-06, plan 02-09,
 * internal/agui/spend_overview_api.go). Reconciliation tier (D-08): sourced from
 * OpenRouter's own key roster + analytics, periodically refreshed, and NEVER the number
 * CRED-05's refusal or CRED-06's Credit panel reads — those stay on Aura's in-band ledger,
 * and the two will legitimately disagree during the provider's measured lag (M-07).
 */
export interface SpendOverviewKPI {
  readonly metric: string;
  readonly value: number;
  /** null = no delta — the decided backstop for an undefined percent change against a
   * zero prior-period value (openrouterprovision.DeltaPercent). Never a fabricated number. */
  readonly delta_percent: number | null;
  readonly series: readonly number[];
}

/** One Top-Identities-by-spend row. masked_label is OpenRouter's own masked form
 * (e.g. "sk-or-v1-caa...61c"); never a key, a hash, or a management credential. */
export interface SpendOverviewIdentity {
  readonly identity_id: string;
  readonly name: string;
  readonly masked_label: string;
  readonly lifetime_spend: number;
}

export interface SpendOverviewOverAllocation {
  readonly triggered: boolean;
  readonly sum_caps: number;
  readonly available: number;
  /** Keys with no limit (an admin's own): nothing to add to sum_caps, yet they draw on the same
   * credit. */
  readonly uncapped_keys: number;
}

export interface SpendOverviewResponse {
  readonly kpis: readonly SpendOverviewKPI[];
  readonly top_identities: readonly SpendOverviewIdentity[];
  readonly over_allocation: SpendOverviewOverAllocation;
}

export function fetchSpendOverview(): Promise<SpendOverviewResponse> {
  return getJSON<SpendOverviewResponse>('/api/admin/spend/overview');
}
