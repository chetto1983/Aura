// The connectors' data layer (GET/POST /api/governance/mcp*, /api/connect/whatsapp/*). Every call
// is same-origin and a non-200, 401 included, throws, so a page shows the failure and never a blank
// list. Each `{name}` path segment is encoded.

import { getJSON, isTrue, sendJSON, stringValue } from '../api/json';

export const GOV_MCP_PATH = '/api/governance/mcp';

/** One redacted MCP env-KEY chip. The VALUE is never serialized by the backend
 * (T-28-02-01) — only the key name and a redacted flag reach the wire. */
export interface McpEnvChip {
  readonly key: string;
  readonly redacted: boolean;
}

/** How a connector stands for the signed-in person, as the server decides it. */
export type ConnectorState =
  'ready' | 'connected' | 'sign_in' | 'asleep' | 'starting' | 'off' | 'error';

/** A text in the cockpit's two languages. */
export interface LocalText {
  readonly it: string;
  readonly en: string;
}

/** One static MCP server row (GET /api/governance/mcp). */
export interface McpServerRow {
  readonly name: string;
  readonly source: string;
  readonly trust: string;
  readonly riskPolicy: string;
  readonly runtime: string;
  readonly startupState: string;
  readonly authStatus: string;
  readonly profiles: readonly string[];
  readonly envKeys: readonly McpEnvChip[];
  /** True only when the row is stored in the managed registry and can be deleted.
   * Default-on appliance recipes are derived policy: they can be disabled, not removed. */
  readonly removable: boolean;
  readonly lastError?: string;
  /** The connector's name and sentence in words, empty for one that has none. */
  readonly title?: LocalText;
  readonly about?: LocalText;
  /** The name of its drawing. */
  readonly icon?: string;
}

/** The live per-server probe result (GET /api/governance/mcp/{name}/probe). */
export interface McpProbeResult {
  readonly name: string;
  readonly ok: boolean;
  readonly tool_count: number;
  readonly detail: string;
  readonly err?: string;
  readonly state?: ConnectorState;
}

function stringList(value: unknown): readonly string[] {
  if (!Array.isArray(value)) return [];
  return value.filter((entry): entry is string => typeof entry === 'string');
}

function envChipList(value: unknown): readonly McpEnvChip[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap((entry): McpEnvChip[] => {
    if (entry === null || typeof entry !== 'object') return [];
    const raw = entry as Record<string, unknown>;
    const key = stringValue(raw.key);
    if (key === '') return [];
    return [{ key, redacted: raw.redacted === true }];
  });
}

function localText(value: unknown): LocalText {
  const raw = (value ?? {}) as Record<string, unknown>;
  return { it: stringValue(raw.it), en: stringValue(raw.en) };
}

function normalizeMcpServerRow(row: McpServerRow): McpServerRow {
  const raw = row as unknown as Record<string, unknown>;
  const normalized: McpServerRow = {
    name: stringValue(raw.name),
    source: stringValue(raw.source),
    trust: stringValue(raw.trust),
    riskPolicy: stringValue(raw.riskPolicy),
    runtime: stringValue(raw.runtime),
    startupState: stringValue(raw.startupState),
    authStatus: stringValue(raw.authStatus),
    profiles: stringList(raw.profiles),
    envKeys: envChipList(raw.envKeys),
    removable: raw.removable === true,
    title: localText(raw.title),
    about: localText(raw.about),
    icon: stringValue(raw.icon),
  };
  return typeof raw.lastError === 'string'
    ? { ...normalized, lastError: raw.lastError }
    : normalized;
}

/** GET /api/governance/mcp — the static MCP registry rows (always renders; the live probe
 * is a separate per-row call). Rejects on a non-200 (incl. 401) so the board shows the
 * auth/error state, never a blank list (T-28-03-04). */
export async function fetchMcpServers(): Promise<readonly McpServerRow[]> {
  const body = await getJSON<{ servers?: readonly McpServerRow[] }>(GOV_MCP_PATH);
  return (body.servers ?? []).map(normalizeMcpServerRow);
}

/** GET /api/governance/mcp/{name}/probe — the bounded LIVE probe for ONE server. Each row
 * fires its own query so a hung/dead server resolves to its own timed-out/error result
 * without stalling siblings (T-28-03-05). */
export function probeMcpServer(name: string): Promise<McpProbeResult> {
  return getJSON<McpProbeResult>(`${GOV_MCP_PATH}/${encodeURIComponent(name)}/probe`);
}

/** What Aura does with a tool: uses it alone, asks first, or may not use it. */
export type ToolAnswer = 'runs' | 'asks' | 'forbidden';

/** One tool of a connector (GET /api/governance/mcp/{name}/tools). */
export interface ConnectorTool {
  /** The name Aura registered it by, which a rule on it is kept by. */
  readonly tool: string;
  readonly name: string;
  /** What its server calls it in words, empty when it gives none. */
  readonly title: string;
  readonly answer: ToolAnswer;
}

/** GET /api/governance/mcp/{name}/tools: the connector's tools, each with the gateway's answer for
 * the signed-in person. An answer this build does not know reads as asking first. */
export async function fetchConnectorTools(name: string): Promise<readonly ConnectorTool[]> {
  const body = await getJSON<{ tools: readonly Record<string, unknown>[] }>(
    `${GOV_MCP_PATH}/${encodeURIComponent(name)}/tools`,
  );
  return body.tools.map(({ tool, name: ownName, title, answer }) => ({
    tool: stringValue(tool),
    name: stringValue(ownName),
    title: stringValue(title),
    answer: answer === 'runs' || answer === 'forbidden' ? answer : 'asks',
  }));
}

// === Phase-29 MCP write surface (MCPW-01/02/03) ===
// The request/response shapes mirror internal/agui/governance_write_seam.go +
// governance_write_api.go (29-02). Env values NEVER cross the wire — the response carries
// ONLY key-only redacted chips (McpEnvChip). The install request is either a `recipe` name
// (resolved against the built-in catalog) or a custom command/url; `env` rows are submitted
// as `KEY=value` strings (a secret may be left as its redacted `${KEY}` placeholder, which
// the backend preserves).

/** POST /api/governance/mcp install request (recipe OR custom). */
export interface McpInstallRequest {
  readonly name: string;
  readonly recipe?: string;
  readonly command?: string;
  readonly args?: readonly string[];
  readonly url?: string;
  readonly type?: string;
  readonly env?: readonly string[];
  /** Where a custom stdio server runs: the Aura host (default) or each identity's box. */
  readonly runtime?: 'local' | 'box';
  /** A box server's first-start budget, 1-600 s; unset means 30. */
  readonly initTimeoutSec?: number;
}

/** The common MCP write response (install/env/trust/lifecycle). EnvKeys are key-only
 * redacted chips; cliEquivalent + destination preview the install; warnings carry the soft
 * required-var-still-placeholder list; probe is the post-write live tool count (fail-soft). */
export interface McpWriteResponse {
  readonly name: string;
  readonly envKeys: readonly McpEnvChip[];
  readonly cliEquivalent?: string;
  readonly destination?: string;
  readonly warnings?: readonly string[];
  readonly probe?: McpProbeResult;
}

/** POST /api/governance/mcp — install a recipe/custom MCP server. A duplicate name throws
 * `Error("HTTP 409")` (the caller surfaces the inline duplicate-name field error). */
export function installMcpServer(req: McpInstallRequest): Promise<McpWriteResponse> {
  return sendJSON<McpWriteResponse>('POST', GOV_MCP_PATH, req);
}

/** PATCH /api/governance/mcp/{name}/env — apply the submitted env rows over the stored entry.
 * A secret left as its redacted `${KEY}` placeholder is preserved by the backend merge; a real
 * value rotates; a non-secret edits/clears in place. No value is echoed back (key-only). */
export function setMcpServerEnv(name: string, env: readonly string[]): Promise<McpWriteResponse> {
  return sendJSON<McpWriteResponse>('PATCH', `${GOV_MCP_PATH}/${encodeURIComponent(name)}/env`, {
    env,
  });
}

/** POST /api/governance/mcp/{name}/trust — operator-direct trust-approve with a reason. */
export function trustMcpServer(
  name: string,
  trustClass: string,
  reason: string,
): Promise<McpWriteResponse> {
  return sendJSON<McpWriteResponse>('POST', `${GOV_MCP_PATH}/${encodeURIComponent(name)}/trust`, {
    class: trustClass,
    reason,
  });
}

/** POST /api/governance/mcp/{name}/(enable|disable) — the reversible lifecycle toggle. */
export function setMcpServerEnabled(name: string, enabled: boolean): Promise<McpWriteResponse> {
  const verb = enabled ? 'enable' : 'disable';
  return sendJSON<McpWriteResponse>('POST', `${GOV_MCP_PATH}/${encodeURIComponent(name)}/${verb}`);
}

/** DELETE /api/governance/mcp/{name} — remove the server (returns 204). */
export async function removeMcpServer(name: string): Promise<void> {
  await sendJSON<unknown>('DELETE', `${GOV_MCP_PATH}/${encodeURIComponent(name)}`);
}

// === Cockpit "Connect" — WhatsApp device-linking (connect_api.go) ===
// The three /api/connect/whatsapp/* routes proxy the aura-whatsapp bridge management REST
// behind the SAME governance.write gate. They reuse the getJSON/sendJSON helpers (same-origin,
// Accept: application/json, a non-200 THROWS `Error("HTTP <n>")`) so a bridge-offline state
// surfaces as a VISIBLE error in the connect section, never a silent blank. The qr.png is an
// <img> source (a binary PNG rendered server-side), so its path is exported rather than fetched.

/** The exact qr.png route. The connect UI appends a cache-bust query (`?ts=…`) so each ~3s
 * tick re-fetches the rotated QR; Cache-Control: no-store on the response is the belt. */
export const WHATSAPP_CONNECT_QR_PATH = '/api/connect/whatsapp/qr.png';

/** GET /api/connect/whatsapp/status — the bridge link state passthrough. */
export interface WhatsAppConnectStatus {
  readonly state: string;
  readonly paired: boolean;
  readonly jid: string;
  readonly connected: boolean;
  readonly qrAvailable: boolean;
}

/** GET /api/connect/whatsapp/status — the device-link state. Rejects on a non-200 (incl. 401/
 * 503 bridge-unconfigured) so the connect section shows the offline/error note. */
export async function whatsappConnectStatus(): Promise<WhatsAppConnectStatus> {
  const raw = await getJSON<Record<string, unknown>>('/api/connect/whatsapp/status');
  return {
    state: stringValue(raw.state),
    paired: isTrue(raw.paired),
    jid: stringValue(raw.jid),
    connected: isTrue(raw.connected),
    qrAvailable: isTrue(raw.qr_available),
  };
}

/** POST /api/connect/whatsapp/logout — drop the paired session (operator Unlink). */
export async function whatsappConnectLogout(): Promise<void> {
  await sendJSON<unknown>('POST', '/api/connect/whatsapp/logout');
}

/** isWhatsAppServer detects the WhatsApp MCP server by recipe/source (preferred) with a
 * name/source-substring fallback, so a connector page knows when its account is a paired phone.
 * Pure; lives here (not the component file) so WhatsAppConnect.tsx exports only components. */
export function isWhatsAppServer(server: {
  readonly name: string;
  readonly source: string;
}): boolean {
  const source = server.source.toLowerCase();
  const name = server.name.toLowerCase();
  return name === 'whatsapp' || source === 'recipe:whatsapp' || source.includes('whatsapp');
}
