import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ACTIVITY_KEY } from '../activity/activityApi';
import { postJSON } from '../api/json';
import { keepEdits, type Texts } from './messageEdits';
import { APPROVAL_GRANTS_KEY } from './useApprovalGrants';

// useApprovals is the APRV-01/02/03 data layer over the plan-25-02 thin REST
// adapter (/api/approvals). It mirrors useRuntimeHealth.ts / useConversations.ts:
// React Query useQuery/useMutation, ALWAYS credentials: 'same-origin' (the SPA is
// served by the very binary exposing the routes, behind the Phase-24 RequireAuth
// whole-origin gate), retry: false so a transient failure surfaces immediately.
//
//   GET  /api/approvals                  → the cross-thread pending queue (Da decidere)
//   POST /api/approvals/{token}/resolve  → accept|decline|cancel resume bridge
//
// The list poll (refetchInterval, mirrored from useRuntimeHealth.ts:61) keeps the Aura
// panel's Da decidere current even when the operator is not viewing the pending thread — an
// ask_user can fire in a background/scheduled run (D-04). The resolve mutation is
// capability-gated server-side (plan 25-02): a 403 surfaces as isError, never a
// silent no-op.

/**
 * GET /api/approvals row — the agui approvalItem projection (plan 25-02
 * approvals_api.go). The question is server-sanitized (SanitizeString, V7). A
 * background/scheduled interrupt carries the owning conversation id so the list can
 * jump straight to that thread's inline card.
 */
export interface Approval {
  readonly token: string;
  readonly conversation_id: string;
  readonly kind: string;
  /** Server-sanitized ask_user question — rendered completely as escaped React text. */
  readonly question: string;
  /** Canonical-bound display metadata; it is non-authoritative and the question remains the consent payload. */
  readonly presentation?: ApprovalPresentation;
  /** Raw JSON option set (string[] | null) the pause offered; absent for free-form. */
  readonly options?: unknown;
  readonly priority: number;
  /** Proxied-from-child (flat swarm-worker) id; "" / absent for a direct call. */
  readonly source?: string;
  /** D-06: a terminal (expired / auto-resolved) marker so the row never vanishes. */
  readonly terminal?: boolean;
  /** The call a tool approval parked; a decline marks it refused (spec 2026-10-12). */
  readonly tool_call_id?: string;
  /** A tool approval's declared title and whom it sends to, as its history row reads them. */
  readonly title?: string;
  readonly recipients?: string;
  /** Set when the call is a message that leaves; absent for any other approval. */
  readonly message?: ApprovalMessage;
}

export interface ApprovalMessage {
  /** The arguments the operator may correct before it is sent, in order; empty when none. */
  readonly fields: readonly string[];
  /** The start of the first of them, on one line. */
  readonly subject: string;
  /** The ones corrected on this page (withTexts): the server never sends it. */
  readonly edited?: readonly string[];
}

export interface ApprovalPresentation {
  readonly key: string;
  readonly params: Readonly<Record<string, string>>;
}

/** The three resolve verbs (D-05) — 1:1 with askuser.Action* (store.go:35-37). */
export type ResolveAction = 'accept' | 'decline' | 'cancel';

export interface ResolveVars {
  readonly token: string;
  readonly action: ResolveAction;
  /**
   * The operator's answer text — sent ONLY for accept. For decline/cancel the
   * server injects its own content (declinedContent / auto-resolve marker), so a
   * caller MUST NOT pass operator text on a decline (deny != accept, T-25-17).
   */
  readonly content?: string;
  /** The texts the operator corrected in the message an accept sends, by field. */
  readonly edits?: Texts | undefined;
  /** Asks the server to make the conversation go on after its last answer: no page here will. */
  readonly continues?: boolean;
}

export const APPROVALS_KEY = 'approvals';
export const APPROVALS_REFETCH_INTERVAL_MS = 5000;

/** A read the query gave up has an old list, and keepEdits would drop by it: it ends unread. */
async function fetchApprovals(signal: AbortSignal): Promise<Approval[]> {
  const res = await fetch('/api/approvals', {
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
  });
  if (!res.ok) {
    throw new Error(`HTTP ${String(res.status)}`);
  }
  // The endpoint returns a JSON array; coerce defensively so a non-array body
  // (e.g. an unexpected envelope) can never crash a downstream .filter/.length.
  const body: unknown = await res.json();
  signal.throwIfAborted();
  const rows = Array.isArray(body) ? (body as Approval[]) : [];
  keepEdits(new Set(rows.map((row) => row.token)));
  return rows;
}

/**
 * The runner's verdict on a resolved pause (Go: runner.ResolveOutcome). It is a semantic code,
 * never display text — the runner is not locale-aware, so each surface renders its own copy.
 * Only 'continue' means the model has more work this turn; 'approved'/'rejected' are worker-owned
 * approvals: the worker continues on its own, so re-driving them would resume a turn that does
 * not exist. 'continued' answers `continues`: the server has that work in charge.
 */
export type ResolveOutcome =
  'continue' | 'continued' | 'approved' | 'rejected' | 'pending' | 'terminated';

export interface ResolveDirective {
  readonly outcome: ResolveOutcome;
  readonly remaining: number;
}

// The resolve POST returns 200 with the ResolveDirective; a non-2xx (incl. the 403 capability
// gate and the 404 already-resolved) is a thrown error the mutation surfaces.
function postResolve({
  token,
  action,
  content,
  edits,
  continues,
}: ResolveVars): Promise<ResolveDirective> {
  // accept carries the operator content; decline/cancel send NO content — the
  // server owns the declined/auto-resolve text (T-25-17 footgun guard at the wire).
  const body =
    action === 'accept'
      ? { action, content: content ?? '', ...(edits === undefined ? {} : { edits }) }
      : { action };
  return postJSON(`/api/approvals/${encodeURIComponent(token)}/resolve`, {
    ...body,
    ...(continues === true ? { continue: true } : {}),
  });
}

export const approvalsRead = {
  queryKey: [APPROVALS_KEY],
  queryFn: ({ signal }: { readonly signal: AbortSignal }) => fetchApprovals(signal),
  retry: false,
};

/**
 * GET /api/approvals — the polled cross-thread pending queue behind Da decidere and
 * its dot (D-04). The poll keeps them live for a background/scheduled interrupt the
 * operator is not viewing.
 */
export function useApprovals() {
  return useQuery({
    ...approvalsRead,
    refetchInterval: APPROVALS_REFETCH_INTERVAL_MS,
  });
}

/**
 * POST /api/approvals/{token}/resolve — the three-verb resume bridge (D-05). On
 * success it invalidates the approvals query so Da decidere drops the resolved
 * row immediately (and the inline card transitions to its terminal chip), and the
 * Activity panel and the standing grants, which a decision and an "always" change.
 */
export function useResolveApproval() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: postResolve,
    onSuccess: () => {
      for (const key of [APPROVALS_KEY, ACTIVITY_KEY, APPROVAL_GRANTS_KEY]) {
        void queryClient.invalidateQueries({ queryKey: [key] });
      }
    },
  });
}
