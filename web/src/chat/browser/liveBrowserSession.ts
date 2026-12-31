// Which agent-browser session a turn leaves open for the user to see (prd.md §12). The chat
// offers the live view itself (a card that opens the panel) rather than waiting for the model to
// write its link: measured 2026-09-27 on the lab VM, a model that never loaded the browser skill
// opened a login page and told the user to sign in, with no link and no session name.

const BROWSER_TOOL_PREFIX = 'browser__agent_browser_';
const CLOSE_TOOL = `${BROWSER_TOOL_PREFIX}close`;
const OPEN_TOOL = `${BROWSER_TOOL_PREFIX}open`;
const TAB_NEW_TOOL = `${BROWSER_TOOL_PREFIX}tab_new`;
const OPENS: ReadonlySet<unknown> = new Set([OPEN_TOOL, TAB_NEW_TOOL]);
// It lists agent-browser's MCP profiles and touches no browser: a turn of only these shows none.
const PROFILES_TOOL = `${BROWSER_TOOL_PREFIX}tools_profiles`;
// agent-browser's own name for a call that names none (AGENT_BROWSER_SESSION).
const DEFAULT_SESSION = 'default';
// The relay and the server accept no other name.
const SESSION_NAME = /^[A-Za-z0-9_-]{1,48}$/;

interface ToolCallPart {
  readonly type?: unknown;
  readonly toolCallId?: unknown;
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
  /** No result yet: a card with no session is still waiting for this call, not ended. */
  readonly running: boolean;
  /** The call errored: a card with no session says so, rather than that the browser closed. */
  readonly failed: boolean;
}

export interface TurnBrowser {
  /** What the turn's last settled browser call left open: null once closed, or never settled. */
  readonly session: string | null;
  /**
   * The session the card looks at and links to. It is `session`, or with none known open the one
   * the last call names, unless that call was to open a page or is closing it: a click, or the
   * close itself, can fail on a page that is still there.
   */
  readonly view: string | null;
  /** Index of the turn's first message after the user's. */
  readonly turnStart: number;
  /** Hostname of the page `view`'s session was last sent to, in any turn, else ''. */
  readonly site: string;
  /** The turn's last browser call, running included. */
  readonly step: TurnBrowserStep;
  /** That call's id: two calls of the same step are two changes of the page. */
  readonly callId: string;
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
  const parts = partsOf(messages.slice(turnStart));
  const last = lastBrowserCall(parts);
  if (last === null) return null;
  const session = lastBrowserSession(parts);
  // A close that failed may have closed nothing.
  const closing = last.toolName === CLOSE_TOOL && last.isError !== true;
  const mayBeOpen = !OPENS.has(last.toolName) && !closing;
  const view = session ?? (mayBeOpen ? sessionArg(last.argsText) : null);
  return {
    session,
    view,
    turnStart,
    // With no view, the running or failed open's own session.
    site: lastOpenSite(partsOf(messages), view ?? sessionArg(last.argsText)),
    step: stepOf(last),
    callId: typeof last.toolCallId === 'string' ? last.toolCallId : '',
  };
}

// The first words of the card's line, by what the call does to the page. A call with none of its
// own is "using" it.
const WORDS: readonly (readonly [string, RegExp])[] = [
  ['opening', /^(?:open|tab_new|back|forward|reload)$/],
  ['reading', /^(?:read|snapshot|screenshot|scroll|get_.*|wait_.*)$/],
  ['filling', /^(?:fill|type|select|check|uncheck|press)$/],
];

// Every browser row asks about the same thread at each update: it is walked once per thread.
const walked = new WeakMap<readonly TurnMessage[], readonly unknown[]>();

function partsOf(messages: readonly TurnMessage[]): readonly unknown[] {
  let parts = walked.get(messages);
  if (parts === undefined) {
    parts = messages.flatMap((message) =>
      Array.isArray(message.content) ? (message.content as unknown[]) : [],
    );
    walked.set(messages, parts);
  }
  return parts;
}

/** What a browser tool's call does, in the key of its words; null for any other tool. */
export function browserWords(toolName: string): string | null {
  if (!toolName.startsWith(BROWSER_TOOL_PREFIX)) return null;
  const verb = toolName.slice(BROWSER_TOOL_PREFIX.length);
  return WORDS.find(([, verbs]) => verbs.test(verb))?.[0] ?? 'using';
}

/**
 * The site of the page a browser call was made on, as a person reads it; '' when not known. A call
 * that opens a page says the address it tried, whether it got there or not.
 */
export function callSite(messages: readonly TurnMessage[], callId: string): string {
  const parts = partsOf(messages);
  const at = parts.findIndex((part) => (part as ToolCallPart | null)?.toolCallId === callId);
  const call = parts[at] as ToolCallPart | undefined;
  if (call === undefined || browserWords(String(call.toolName)) === null) return '';
  return plainSite(
    OPENS.has(call.toolName)
      ? hostnameArg(call.argsText)
      : lastOpenSite(parts.slice(0, at), sessionArg(call.argsText)),
  );
}

const plainSite = (hostname: string) => hostname.replace(/^www\./, '');

/** A step in words a person reads: the i18n key of the line and the site it names. */
export function stepWords(step: TurnBrowserStep, site: string): { key: string; site: string } {
  const words = browserWords(`${BROWSER_TOOL_PREFIX}${step.verb}`) ?? 'using';
  const name = plainSite(site);
  return { key: cardLine(words, name), site: name };
}

/** The i18n key of the line that says `words` of a page of `site`, '' when not known. */
export function cardLine(words: string, site: string): string {
  return `browserLive.card.${words}${site === '' ? 'Nowhere' : ''}`;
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

/** A failed call reached no page, and another session's page is not the one shown. */
function lastOpenSite(content: readonly unknown[], session: string | null): string {
  for (let i = content.length - 1; i >= 0; i -= 1) {
    const part = content[i] as ToolCallPart | null;
    if (part?.type !== 'tool-call' || part.isError === true) continue;
    if (!OPENS.has(part.toolName)) continue;
    if (session !== null && sessionArg(part.argsText) !== session) continue;
    const site = hostnameArg(part.argsText);
    if (site !== '') return site;
  }
  return '';
}

// Only a web page has a site: an error page's own address (chrome-error://chromewebdata/) is
// nothing to a person. The browser takes an address without its scheme as https.
function hostnameArg(argsText: unknown): string {
  try {
    const url = (
      JSON.parse(typeof argsText === 'string' ? argsText : '') as { url?: unknown } | null
    )?.url;
    if (typeof url !== 'string') return '';
    const bare = !url.includes(':') && url.split('/')[0]?.includes('.') === true;
    const { protocol, hostname } = new URL(bare ? `https://${url}` : url);
    return protocol === 'http:' || protocol === 'https:' ? hostname : '';
  } catch {
    return '';
  }
}
