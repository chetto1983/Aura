// Which agent-browser session a turn leaves open for the user to see (prd.md §12). The chat
// offers the live view itself (a card that opens the panel) rather than waiting for the model to
// write its link: measured 2026-09-27 on the lab VM, a model that never loaded the browser skill
// opened a login page and told the user to sign in, with no link and no session name.

import { summarizeArgs } from '../toolSummary';

const BROWSER_TOOL_PREFIX = 'browser__agent_browser_';
const CLOSE_TOOL = `${BROWSER_TOOL_PREFIX}close`;
const OPEN_TOOL = `${BROWSER_TOOL_PREFIX}open`;
// It lists agent-browser's MCP profiles and touches no browser: a turn of only these shows none.
const PROFILES_TOOL = `${BROWSER_TOOL_PREFIX}tools_profiles`;
// agent-browser's own name for a call that names none (AGENT_BROWSER_SESSION).
const DEFAULT_SESSION = 'default';
// The relay and the server accept no other name.
const SESSION_NAME = /^[A-Za-z0-9_-]{1,48}$/;

interface ToolCallPart {
  readonly type?: unknown;
  readonly toolName?: unknown;
  readonly argsText?: unknown;
  readonly result?: unknown;
  readonly isError?: unknown;
}

interface TurnMessage {
  readonly role: string;
  readonly content: unknown;
}

export interface TurnBrowserStep {
  /** The tool name after `browser__agent_browser_`. */
  readonly verb: string;
  readonly summary: string;
  /** No result yet: a card with no session is still waiting for this call, not ended. */
  readonly running: boolean;
  /** The call errored: a card with no session says so, rather than that the browser closed. */
  readonly failed: boolean;
}

export interface TurnBrowser {
  /** What the turn's last settled browser call left open: null once closed, or never settled. */
  readonly session: string | null;
  /** Index of the turn's first message after the user's. */
  readonly turnStart: number;
  /** Hostname of the last `open` call's url, else ''. */
  readonly site: string;
  /** The turn's last browser call, running included. */
  readonly step: TurnBrowserStep;
}

/**
 * What the thread's latest turn did with the browser, or null when it made no browser call. Its
 * session is the one its last settled call left open, null once that call closed it. The turn is
 * every message after the user's last one, since a replayed turn arrives as one assistant message
 * per model call. Running and failed calls leave no page to show, so they do not set the session,
 * but the last of them is still the step.
 */
export function turnBrowser(messages: readonly TurnMessage[]): TurnBrowser | null {
  let turnStart = messages.length;
  while (turnStart > 0 && messages[turnStart - 1]?.role !== 'user') turnStart -= 1;
  const parts = messages
    .slice(turnStart)
    .flatMap((message) => (Array.isArray(message.content) ? (message.content as unknown[]) : []));
  const last = lastBrowserCall(parts);
  if (last === null) return null;
  return {
    session: lastBrowserSession(parts),
    turnStart,
    site: lastOpenSite(parts),
    step: stepOf(last),
  };
}

/** The turn's last browser tool call that `accept` takes, whatever its state. */
function lastBrowserCall(
  content: readonly unknown[],
  accept: (part: ToolCallPart) => boolean = () => true,
): ToolCallPart | null {
  for (let i = content.length - 1; i >= 0; i -= 1) {
    const part = content[i] as ToolCallPart | null;
    if (part?.type !== 'tool-call' || typeof part.toolName !== 'string') continue;
    if (part.toolName === PROFILES_TOOL || !part.toolName.startsWith(BROWSER_TOOL_PREFIX)) continue;
    if (accept(part)) return part;
  }
  return null;
}

function stepOf(part: ToolCallPart): TurnBrowserStep {
  const toolName = part.toolName as string;
  const settled = typeof part.result === 'string';
  return {
    verb: toolName.slice(BROWSER_TOOL_PREFIX.length),
    summary: summarizeArgs(toolName, typeof part.argsText === 'string' ? part.argsText : ''),
    running: !settled,
    failed: settled && part.isError === true,
  };
}

function lastBrowserSession(content: readonly unknown[]): string | null {
  const part = lastBrowserCall(
    content,
    (call) => typeof call.result === 'string' && call.isError !== true,
  );
  if (part === null || part.toolName === CLOSE_TOOL) return null;
  return sessionArg(part.argsText);
}

function sessionArg(argsText: unknown): string | null {
  let args: unknown;
  try {
    args = JSON.parse(typeof argsText === 'string' && argsText !== '' ? argsText : '{}');
  } catch {
    return null;
  }
  const session = (args as { session?: unknown } | null)?.session ?? DEFAULT_SESSION;
  return typeof session === 'string' && SESSION_NAME.test(session) ? session : null;
}

function lastOpenSite(content: readonly unknown[]): string {
  for (let i = content.length - 1; i >= 0; i -= 1) {
    const part = content[i] as ToolCallPart | null;
    if (part?.type !== 'tool-call' || part.toolName !== OPEN_TOOL) continue;
    const site = hostnameArg(part.argsText);
    if (site !== '') return site;
  }
  return '';
}

function hostnameArg(argsText: unknown): string {
  try {
    const url = (
      JSON.parse(typeof argsText === 'string' ? argsText : '') as { url?: unknown } | null
    )?.url;
    return typeof url === 'string' ? new URL(url).hostname : '';
  } catch {
    return '';
  }
}
