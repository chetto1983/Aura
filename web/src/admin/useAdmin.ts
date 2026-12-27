// useAdmin.ts is the React Query data layer for the MUSR-01 admin surfaces plus Phase 2's
// identity-removal and per-identity credit surfaces. It mirrors useConversations.ts:
// useQuery/useMutation over the thin adminApi REST adapter, retry:false so a 403/failure
// surfaces immediately (a non-admin's /api/admin/* fetch is denied server-side), and
// mutations invalidate the roster (and, for credit, the identity's own credit read) so a
// change reflects at once.

import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { HttpError } from '../api/json';
import {
  IDENTITY_CREATE,
  fetchAdminIdentities,
  fetchAudit,
  fetchIdentityCredit,
  fetchMe,
  fetchSpendOverview,
  hasCapability,
  removeIdentity,
  setIdentityCredit,
  type AdminIdentity,
  type CreditSetPatch,
} from './adminApi';

const IDENTITIES_KEY = ['admin', 'identities'] as const;

// A 401 from /api/me is the server ending the session, and sessionExpiry is already leaving for
// /login: nothing is wrong with Aura, and there is nothing to ask again.
function isSignedOut(error: unknown): boolean {
  return error instanceof HttpError && error.status === 401;
}

/**
 * useCapabilities reads the caller's own capabilities (GET /api/me) and derives isAdmin from
 * identity.create (D-02/RBAC-06's administrative pair — identity.create and identity.delete
 * are always granted together at bootstrap, so checking either one is equivalent). Every
 * identity holds governance.write as of D-01, so that capability no longer distinguishes an
 * admin from a member — deriving isAdmin from it would show every user the admin surface the
 * moment it lands (the regression this derivation exists to avoid). Fails CLOSED: while
 * loading or on error, isAdmin is false, so admin surfaces never flash to a user whose grants
 * are unconfirmed.
 */
export function useCapabilities({ retryEvery }: { readonly retryEvery?: number } = {}) {
  const query = useQuery({
    queryKey: ['me'],
    queryFn: fetchMe,
    retry: false,
    staleTime: 60_000,
    // A module turned on elsewhere, or a grant, reaches a cockpit left open for days.
    refetchOnWindowFocus: true,
    // A reader that mounts after a failure must not ask again by itself: with no data that reads
    // as loading, and the gate answered by unmounting the reader, which then mounted and asked.
    retryOnMount: false,
    // Only the gate passes `retryEvery`, so there is one timer however many read the answer.
    refetchInterval: (current) =>
      current.state.data === undefined &&
      current.state.errorUpdateCount > 0 &&
      !isSignedOut(current.state.error)
        ? (retryEvery ?? false)
        : false,
  });
  const capabilities = query.data?.capabilities ?? [];
  const rawWindow = query.data?.context_window;
  return {
    capabilities,
    identityId: query.data?.identity_id ?? '',
    identityName: query.data?.name ?? '',
    // The modules that are on; undefined until an answer, and from a daemon without modules.
    modules: query.data?.modules,
    isAdmin: hasCapability(capabilities, IDENTITY_CREATE),
    answered: query.data !== undefined,
    // True from the first failure until an answer, through the requests in between. A read that
    // is paused because the browser is offline counts: nothing is in flight to wait for.
    unanswered:
      query.data === undefined &&
      !isSignedOut(query.error) &&
      (query.errorUpdateCount > 0 || query.fetchStatus === 'paused'),
    retry: () => query.refetch({ cancelRefetch: false }),
    // A request is on the wire: false for one paused while the browser is offline.
    fetching: query.fetchStatus === 'fetching',
    // contextWindow is undefined while loading/erroring/unwired (context_window <= 0) so
    // RuntimeFooter's own DEFAULT_CONTEXT_WINDOW fallback applies instead of a false 0-token gauge.
    contextWindow:
      rawWindow !== undefined && Number.isFinite(rawWindow) && rawWindow > 0
        ? rawWindow
        : undefined,
    // True only when the server said false: a notice that showed while loading or on an
    // error would flash on every strict deployment.
    policiesInert: query.data?.policies_enforced === false,
    // The narrower notice: policies apply, standing approvals do not (server_production). Where
    // neither applies, policiesInert already says so.
    grantsInert: query.data?.policies_enforced === true && query.data.grants_applied === false,
    // Undefined while loading, on an error, or from a daemon that predates the field, so the
    // security section offers nothing it has not read.
    totpEnabled: query.data?.totp_enabled,
    // True only when the server said so; the server's own gate refuses the routes either way.
    passwordChangeRequired: query.data?.password_change_required === true,
  };
}

/** useAdminIdentities reads the identity roster + each identity's grants (admin only). */
export function useAdminIdentities() {
  return useQuery<readonly AdminIdentity[]>({
    queryKey: IDENTITIES_KEY,
    queryFn: fetchAdminIdentities,
    retry: false,
  });
}

/** useAudit reads the per-user activity feed for the selected identity (D-28). */
export function useAudit(identityId: string, limit: number, offset: number) {
  return useQuery({
    queryKey: ['admin', 'audit', identityId, limit, offset],
    queryFn: () => fetchAudit(identityId, limit, offset),
    enabled: identityId !== '',
    retry: false,
  });
}

const creditKey = (identityId: string) => ['admin', 'credit', identityId] as const;

/** useIdentityCredit reads one identity's cap/reset/remaining/spend (CRED-03/CRED-06).
 * Disabled until an identity id is known. */
export function useIdentityCredit(identityId: string) {
  return useQuery({
    queryKey: creditKey(identityId),
    queryFn: () => fetchIdentityCredit(identityId),
    enabled: identityId !== '',
    retry: false,
  });
}

/** useSetIdentityCredit saves a cap/reset-interval change and refreshes both this identity's
 * credit read and the roster (a cap change can affect what the roster's own summary shows). */
export function useSetIdentityCredit() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (vars: { identityId: string; patch: CreditSetPatch }) =>
      setIdentityCredit(vars.identityId, vars.patch),
    onSuccess: (_result, vars) => {
      void client.invalidateQueries({ queryKey: creditKey(vars.identityId) });
      void client.invalidateQueries({ queryKey: IDENTITIES_KEY });
    },
  });
}

/** useRemoveIdentity runs the RBAC-05 removal saga and refreshes the roster on success. */
export function useRemoveIdentity() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (identityId: string) => removeIdentity(identityId),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: IDENTITIES_KEY });
    },
  });
}

/** useSpendOverview reads the account-wide reconciliation surface (RBAC-11/CRED-06,
 * plan 02-09): the five KPI tiles, the Top-Identities-by-spend ranked list, and the
 * over-allocation advisory — all from one call. */
export function useSpendOverview() {
  return useQuery({
    queryKey: ['admin', 'spend-overview'],
    queryFn: fetchSpendOverview,
    retry: false,
  });
}
