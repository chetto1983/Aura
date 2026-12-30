// DisplayPayload — the TypeScript wire mirror of the Go `display.Payload` tagged
// union produced by the backend trust boundary (internal/agent/display, Phase
// 26-01). The backend is the ONLY producer of a rich-renderable payload
// (HARDEN-08): a tool result becomes a typed Payload solely when a trusted Go
// normalizer recognized it. The cockpit attaches the payload to a tool part by
// `tool_call_id` (sseAdapter CUSTOM/aura.display frame) and the DisplayRouter
// switches on `type` — defaulting to the escaped raw card when the type is
// unknown, so untrusted output is never upgraded to a rich render.
//
// Field-for-field with 26-01-SUMMARY "DisplayPayload wire shape". Keys are
// snake_case (the Go JSON tags); the frontend reads them verbatim — no camelCase
// remap, so the contract drift surface is exactly one literal pin test.

import type { McpViewDescriptor } from '../mcpapps/hostProtocol';
import type { SwarmStatus } from './swarmRow';

/**
 * The discriminant — one per Go `display.Kind` constant, plus `mcp_view`.
 *
 * `mcp_view` is the one kind with NO Go Kind behind it: the backend emits an MCP
 * Apps descriptor on its own CUSTOM event (`aura.mcp_view`) and the reducer
 * synthesizes this payload from it, the same way it synthesizes `local_artifact`
 * from `aura.artifact`. It is listed here because the DisplayRouter switches on
 * this union — not because the Go normalizer ever produces one.
 */
export type DisplayKind =
  | 'web_result'
  | 'document'
  | 'code'
  | 'local_artifact'
  | 'table'
  | 'stats'
  | 'system_event'
  | 'swarm_report'
  | 'todo'
  | 'terminal'
  | 'diff'
  | 'scheduled_task'
  | 'mcp_view';

/** A single web-search result row (type=web_result). Mirrors display.WebItem. */
export interface WebItem {
  readonly title: string;
  readonly url: string;
  readonly snippet?: string;
  readonly domain?: string;
  readonly published_at?: string;
  readonly thumbnail?: string;
  readonly ref_id?: string;
}

/** A fetched document (type=document). Mirrors display.Document. */
export interface DisplayDocument {
  readonly title?: string;
  readonly url?: string;
  readonly content_md: string;
}

/** A code/shell body (type=code). Mirrors display.Code. */
export interface DisplayCode {
  readonly body: string;
  readonly lang?: string;
  readonly cancelled?: boolean;
  readonly filename?: string;
  readonly first_line?: number;
  readonly notice?: string;
  readonly extracted?: boolean;
}

export interface DisplayDiff {
  readonly filename: string;
  readonly additions: number;
  readonly deletions: number;
  readonly lines: readonly {
    readonly kind: 'context' | 'added' | 'removed';
    readonly text: string;
  }[];
}

/** A produced file (type=local_artifact). Mirrors display.Artifact. */
export interface DisplayArtifact {
  readonly filename: string;
  readonly size_bytes?: number;
  readonly path?: string;
  /** Present → the delivery was ingested (37A-04): render an authenticated
   *  same-origin download button targeting GET /api/assets/{asset_id}/download.
   *  Absent → the delivery degraded (authenticated-but-ingest-failed, D-02/D-05)
   *  and the card is render-only. */
  readonly asset_id?: string;
  /** File-icon hint only (37A-04) — NEVER trusted as a serve Content-Type; the
   *  download route forces application/octet-stream + nosniff regardless (D-10). */
  readonly mime_type?: string;
}

/** Structured rows (type=table). Mirrors display.Table. */
export interface DisplayTable {
  readonly columns: readonly string[];
  readonly rows: readonly (readonly string[])[];
  readonly notice?: string;
  readonly omitted_rows?: number;
}

export interface DisplayStats {
  readonly items: readonly { readonly label: string; readonly value: number }[];
}

/** One validated todo_write revision (type=todo). */
export interface DisplayTodo {
  readonly items: readonly {
    readonly content: string;
    readonly status: 'pending' | 'in_progress' | 'completed';
    readonly active_form?: string;
  }[];
}

/** A verified completed shell result (type=terminal). */
export interface DisplayTerminal {
  readonly command: string;
  readonly output: string;
  readonly cwd?: string;
  readonly exit_code: number;
  readonly duration_ms?: number;
  readonly truncated?: boolean;
}

/** A classified safe-reason event (type=system_event). Mirrors display.System. */
export interface DisplaySystem {
  readonly class: string;
  readonly reason?: string;
  readonly message?: string;
  readonly severity: 'error' | 'warning';
}

/** A swarm child report (type=swarm_report). Wire-identical to swarm.ChildReport. */
export interface DisplayChildReport {
  readonly goal_index: number;
  readonly child_id: string;
  readonly status: SwarmStatus;
  readonly goal?: string;
  readonly attempts?: number;
  readonly summary?: string;
  readonly error?: string;
  readonly question?: string;
  readonly options?: readonly string[];
  readonly tool_call_id?: string;
}

/** A task a call scheduled (type=scheduled_task). Mirrors display.ScheduledTask. */
export interface DisplayScheduledTask {
  readonly taskId: string;
  /** What the person asked for, empty for a task with no words of its own. */
  readonly name: string;
  readonly kind: string;
  /** The instant of a one-shot. */
  readonly at?: string;
}

/** A registry source entry (D-05) — powers the answer's citations. */
export interface DisplaySource {
  readonly ref_id: string;
  readonly index: number;
  readonly type?: DisplayKind;
  readonly title?: string;
  readonly url?: string;
  readonly snippet?: string;
  /** Why Aura could not open the page: she read only its excerpt. */
  readonly unread?: string;
}

/**
 * The flat tagged union the backend emits on the `aura.display` CUSTOM event and
 * attaches per tool turn in the MESSAGES_SNAPSHOT replay. `tool_call_id` is the
 * sseAdapter correlation key; `type` is the DisplayRouter discriminant; the
 * per-type slot (web_results / document / …) carries the data for that `type`.
 */
export interface DisplayPayload {
  readonly type: DisplayKind;
  readonly tool_call_id: string;
  readonly title?: string;
  readonly web_results?: readonly WebItem[];
  readonly document?: DisplayDocument;
  readonly code?: DisplayCode;
  readonly artifact?: DisplayArtifact;
  readonly table?: DisplayTable;
  readonly stats?: DisplayStats;
  readonly system?: DisplaySystem;
  readonly swarm?: readonly DisplayChildReport[];
  readonly todo?: DisplayTodo;
  readonly terminal?: DisplayTerminal;
  readonly diff?: DisplayDiff;
  readonly scheduled_task?: DisplayScheduledTask;
  readonly sources?: readonly DisplaySource[];
  /** type=mcp_view — the MCP Apps descriptor the frame renders. */
  readonly mcp_view?: McpViewDescriptor;
}

/** Narrow an unknown value to a DisplayPayload (a string `tool_call_id` + a string `type`). */
export function isDisplayPayload(value: unknown): value is DisplayPayload {
  if (typeof value !== 'object' || value === null) return false;
  const candidate = value as { type?: unknown; tool_call_id?: unknown };
  return typeof candidate.type === 'string' && typeof candidate.tool_call_id === 'string';
}
