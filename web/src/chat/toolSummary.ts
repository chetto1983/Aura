import type { DisplayPayload } from './displays/types';
import { resolveLang } from './displays/shiki';

// toolSummary — pure collapsed-row projections for the compact tool card
// (compact-chat spec §3.2 args summarization + §3.4 result meta). NO React, NO
// i18n side effects: summaries are plain strings the row renders as escaped
// text (HARDEN-08 — never markdown/HTML), metas are key+count descriptors the
// component passes through t(). Structured-JSON parsing only — no NLP, no
// regex over natural language.

/** Hard cap against pathological args; the row also CSS-truncates. */
const SUMMARY_MAX = 120;
const COMMAND_MAX = 64;

// Where document_open writes (internal/documents/staged_path.go): its name is the document's id
// hashed, so a subject keeps the file alone.
const STAGED_DIR = /(?:\/workspace\/)?documents\/document-[0-9a-f]{24}(?![0-9a-f])\/?/g;

function withoutStagedDir(_key: string, value: unknown): unknown {
  return typeof value === 'string' ? value.replace(STAGED_DIR, '') : value;
}

function parseArgs(argsText: string): Record<string, unknown> | null {
  const candidates = [argsText, `${argsText}"}`, `${argsText}}`];
  for (const candidate of candidates) {
    try {
      const parsed: unknown = JSON.parse(candidate, withoutStagedDir);
      if (typeof parsed === 'object' && parsed !== null && !Array.isArray(parsed)) {
        return parsed as Record<string, unknown>;
      }
    } catch {
      // partial mid-stream JSON — try the next best-effort closer
    }
  }
  return null;
}

function str(value: unknown): string | undefined {
  return typeof value === 'string' && value.length > 0 ? value : undefined;
}

// An id is nothing to a person: an argument named like one, or a value shaped like one (a UUID, a
// call, a worker), is never the subject.
const ID_NAME = /ids?$/i;
const ID_VALUE =
  /^(?:(?:call_|toolu_)\S*|w\d+(?:-[0-9a-f]{32})?|[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12})$/i;
// An argument that says which call it is, not what it is about.
const VERB_NAME = /^(?:action|command|method|op|operation)$/i;

function firstString(args: Record<string, unknown>): string | undefined {
  for (const [name, value] of Object.entries(args)) {
    const s = str(value);
    if (s === undefined || ID_NAME.test(name) || VERB_NAME.test(name)) continue;
    if (!ID_VALUE.test(s)) return s;
  }
  return undefined;
}

/** A page's site: its address is cut before it says anything. */
function site(value: unknown): string | undefined {
  // Not URL.parse, which older browsers lack.
  try {
    const url = new URL(str(value) ?? '');
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return undefined;
    return url.hostname.replace(/^www\./, '');
  } catch {
    return undefined;
  }
}

/** The tools whose first argument is not what a person would call their subject. */
const SUBJECTS: Readonly<Record<string, (args: Record<string, unknown>) => string | undefined>> = {
  ask_user: (args) => str(args.question),
  board: (args) => str(args.label) ?? str(args.query),
  document_open: (args) => str(args.file_name),
  image_generate: (args) => str(args.prompt),
  mail_follow: () => undefined,
  skill: (args) => str(args.name),
  skill_manage: (args) => str(args.name),
  task: (args) => str((args.payload as { title?: unknown } | null | undefined)?.title),
  // What it asks for is the names of tools.
  tool_search: () => undefined,
  video_generate: (args) => str(args.prompt),
  voice_generate: () => undefined,
  web_fetch: (args) => site(args.url),
};

export function cap(value: string, max: number): string {
  return value.length > max ? `${value.slice(0, max)}…` : value;
}

function firstLine(value: string): string {
  const nl = value.indexOf('\n');
  return nl >= 0 ? value.slice(0, nl) : value;
}

/** The file at the end of a path of the workspace. */
function fileName(path: string): string {
  return (
    path
      .replace(/^\/workspace(?=\/|$)/, '')
      .replace(/\/+$/, '')
      .split('/')
      .at(-1) ?? ''
  );
}

/**
 * One-line humanized args summary per tool family (§3.2). Returns '' while the
 * streamed JSON is not yet parseable — the summary appears when it is. With `fileNames` a file is
 * its name alone.
 */
export function summarizeArgs(toolName: string, argsText: string, fileNames = false): string {
  if (argsText.length === 0) return '';
  const args = parseArgs(argsText);
  if (args === null) return '';

  let out: string | undefined;
  let max = SUMMARY_MAX;
  let isPath = false;
  if (Object.hasOwn(SUBJECTS, toolName)) {
    out = SUBJECTS[toolName]?.(args);
  } else if (toolName.endsWith('_search')) {
    out = str(args.query);
  } else if (toolName.startsWith('fs_')) {
    out = str(args.path);
    isPath = true;
  } else if (toolName === 'shell_exec' || toolName === 'sandbox_exec') {
    const command = str(args.command);
    return command === undefined ? '' : cap(firstLine(command), COMMAND_MAX);
  } else if (toolName.startsWith('memory_')) {
    const verb = toolName.slice('memory_'.length);
    const subject = str(args.query) ?? str(args.key) ?? '';
    out = subject.length > 0 ? `${verb} "${subject}"` : verb;
  } else if (toolName === 'send_file') {
    out = str(args.filename) ?? str(args.path);
    isPath = true;
  } else if (toolName.includes('__')) {
    // MCP tools (server__tool) keep the longer cap.
    out = firstString(args);
  } else {
    out = firstString(args);
    max = COMMAND_MAX;
  }
  if (out === undefined) return '';
  if (fileNames && (isPath || /^\/workspace(\/|$)/.test(out))) out = fileName(out);
  return cap(out, max);
}

/**
 * The collapsed-row meta descriptor (§3.4): a count-interpolated i18n key, or a
 * literal text (document titles), rendered as `t(key, {count})` / text by the
 * row. `prefix` carries the resolved code lang ("json · 12 lines").
 */
export interface ToolResultMeta {
  readonly key?: string;
  readonly count?: number;
  readonly text?: string;
  readonly prefix?: string;
}

export function resultMeta(
  display: DisplayPayload | undefined,
  result: string | undefined,
): ToolResultMeta | null {
  if (display !== undefined) {
    switch (display.type) {
      case 'web_result':
        return { key: 'chat.tool.meta.results', count: display.web_results?.length ?? 0 };
      case 'table':
        return { key: 'display.table.rowCount', count: display.table?.rows.length ?? 0 };
      case 'code': {
        const body = display.code?.body ?? '';
        const count = body.length === 0 ? 0 : body.split('\n').length;
        const lang = resolveLang(display.code?.lang);
        return { key: 'chat.tool.meta.lines', count, ...(lang !== null ? { prefix: lang } : {}) };
      }
      case 'document': {
        const title = display.document?.title;
        return title !== undefined && title.length > 0
          ? { text: title }
          : { key: 'display.document.untitled' };
      }
      default:
        break;
    }
  }
  if (result !== undefined && result.length > 0) {
    return { key: 'chat.tool.meta.chars', count: result.length };
  }
  return null;
}
