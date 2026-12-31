import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { LocalText } from '../governance/mcpApi';
import { APPROVAL_GRANTS_KEY } from './useApprovalGrants';

// useApprovalPolicies is the data layer over the per-identity ask/deny tool policies
// (/api/approvals/policies, prd.md §5, 2026-10-09). It mirrors useApprovalGrants.ts: React
// Query, credentials: 'same-origin', retry: false so a failure surfaces.
//
//   GET  /api/approvals/policies        → the authenticated principal's policies
//   PUT  /api/approvals/policies        → set ask or deny on one subject
//   POST /api/approvals/policies/clear  → drop one, by its two coordinates
//   POST /api/approvals/policies/allow  → let one connector tool run alone
//   GET  /api/approvals/policies/tools  → the tools a policy can name, MCP mounts included
//
// Either policy revokes a standing "always" grant on the same subject server-side, so a PUT
// also invalidates the grants list.

export type ToolPolicy = 'ask' | 'deny';

export interface ApprovalPolicy {
  readonly tool: string;
  readonly action: string;
  readonly subject: string;
  readonly policy: ToolPolicy;
  readonly set_at: string;
  readonly set_by?: string;
}

/** A tool a policy can name. `actions` is present only for a tool the gateway keys by action. */
export interface PolicyTool {
  readonly name: string;
  readonly summary: string;
  /** The title an MCP server declares for its tool, in the server's language. */
  readonly title?: string;
  /** What the connectors' page calls the tool's MCP server. */
  readonly server?: LocalText;
  readonly actions?: readonly string[];
}

export const APPROVAL_POLICIES_KEY = 'approval-policies';
export const POLICY_TOOLS_KEY = 'approval-policy-tools';

const POLICIES_PATH = '/api/approvals/policies';

async function send(method: string, path: string, body?: unknown): Promise<unknown> {
  const init: RequestInit =
    body === undefined
      ? { method, headers: { Accept: 'application/json' }, credentials: 'same-origin' }
      : {
          method,
          headers: { 'Content-Type': 'application/json' },
          credentials: 'same-origin',
          body: JSON.stringify(body),
        };
  const res = await fetch(path, init);
  if (!res.ok) {
    throw new Error(`HTTP ${String(res.status)}`);
  }
  return res.json();
}

async function fetchApprovalPolicies(): Promise<ApprovalPolicy[]> {
  const body = await send('GET', POLICIES_PATH);
  return Array.isArray(body) ? (body as ApprovalPolicy[]) : [];
}

export interface SetPolicyVars {
  readonly tool: string;
  readonly action: string;
  readonly policy: ToolPolicy;
}

export interface ClearPolicyVars {
  readonly tool: string;
  readonly action: string;
}

/** GET /api/approvals/policies — the policies of the authenticated principal. */
export function useApprovalPolicies() {
  return useQuery({
    queryKey: [APPROVAL_POLICIES_KEY],
    queryFn: fetchApprovalPolicies,
    retry: false,
  });
}

/** PUT /api/approvals/policies — set ask or deny on one subject. */
export function putApprovalPolicy(vars: SetPolicyVars): Promise<unknown> {
  return send('PUT', POLICIES_PATH, vars);
}

/** POST /api/approvals/policies/allow — clear the rule on a connector's tool and, where it would
 *  still ask, record the "always" an approval card records. */
export function allowTool(tool: string): Promise<unknown> {
  return send('POST', `${POLICIES_PATH}/allow`, { tool });
}

/** Set ask or deny, then refresh policies and grants. */
export function useSetApprovalPolicy() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: putApprovalPolicy,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: [APPROVAL_POLICIES_KEY] });
      void queryClient.invalidateQueries({ queryKey: [APPROVAL_GRANTS_KEY] });
    },
  });
}

async function fetchPolicyTools(): Promise<PolicyTool[]> {
  const body = await send('GET', `${POLICIES_PATH}/tools`);
  return Array.isArray(body) ? (body as PolicyTool[]) : [];
}

/** GET /api/approvals/policies/tools — the agent's tools, built-in and MCP, by name. */
export function usePolicyTools(options: { readonly staleTime?: number } = {}) {
  return useQuery({
    ...options,
    queryKey: [POLICY_TOOLS_KEY],
    queryFn: fetchPolicyTools,
    retry: false,
  });
}

/** POST /api/approvals/policies/clear — drop one policy and refresh the list. */
export function useClearApprovalPolicy() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (vars: ClearPolicyVars) => send('POST', `${POLICIES_PATH}/clear`, vars),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: [APPROVAL_POLICIES_KEY] });
    },
  });
}
