import { describe, expect, it } from 'vitest';
import { callSite, stepWords, turnBrowser, type TurnBrowserStep } from './liveBrowserSession';

function call(toolName: string, args: object | string, result?: string, isError?: boolean) {
  return {
    type: 'tool-call',
    toolCallId: `${toolName}-${String(Math.random())}`,
    toolName,
    argsText: typeof args === 'string' ? args : JSON.stringify(args),
    ...(result !== undefined ? { result } : {}),
    ...(isError !== undefined ? { isError } : {}),
  };
}

const open = (args: object | string, result = 'YouTube') =>
  call('browser__agent_browser_open', args, result);
const user = (text: string) => ({ role: 'user', content: [{ type: 'text', text }] });
const assistant = (...content: unknown[]) => ({ role: 'assistant', content });
/** One turn: the user's message and a single assistant message holding `parts`. */
const turn = (...parts: unknown[]) =>
  turnBrowser([user('go'), assistant(...parts)])?.session ?? null;

describe('turnBrowser', () => {
  it('names the session the turn opened', () => {
    expect(turn(open({ url: 'https://example.com', session: 'bank' }))).toBe('bank');
  });

  it("falls back to agent-browser's default when the call names none", () => {
    // The VM turn of 2026-09-27: `open` with a url only.
    expect(turn(open({ url: 'https://www.youtube.com/' }))).toBe('default');
    expect(turn(open(''))).toBe('default');
    expect(turn(open('null'))).toBe('default');
  });

  it('follows the last settled browser call, whatever its tool', () => {
    expect(
      turn(
        open({ session: 'docs' }),
        { type: 'text', text: 'Opened.' },
        call('browser__agent_browser_snapshot', { session: 'bank' }, '- button "Sign in"'),
        call('web_search', { query: 'q', session: 'nope' }, 'results'),
      ),
    ).toBe('bank');
  });

  it('reads a turn replayed as one assistant message per model call', () => {
    const messages = [
      user('open youtube'),
      assistant(open({ session: 'yt' })),
      assistant({ type: 'text', text: 'Sign in when ready.' }),
    ];
    expect(turnBrowser(messages)?.session).toBe('yt');
  });

  it("never shows an earlier turn's browser", () => {
    const messages = [
      user('open the bank'),
      assistant(open({ session: 'bank' })),
      user('what time is it?'),
      assistant({ type: 'text', text: 'Noon.' }),
    ];
    expect(turnBrowser(messages)).toBeNull();
  });

  it('passes over a running or failed call to the one before it', () => {
    expect(
      turn(
        open({ session: 'docs' }),
        call('browser__agent_browser_click', { session: 'other' }),
        call('browser__agent_browser_click', { session: 'broken' }, 'boom', true),
      ),
    ).toBe('docs');
  });

  it('keeps the turn after the agent closes the browser', () => {
    const result = turnBrowser([
      user('go'),
      assistant(
        open({ url: 'https://example.com', session: 'bank' }),
        call('browser__agent_browser_close', { session: 'bank' }, 'closed'),
      ),
    ]);
    expect(result).not.toBeNull();
    expect(result?.session).toBeNull();
    expect(result?.step?.verb).toBe('close');
    expect(result?.site).toBe('example.com');
  });

  it('keeps a turn whose only call is a close', () => {
    const result = turnBrowser([
      user('go'),
      assistant(call('browser__agent_browser_close', '{}', 'closed')),
    ]);
    expect(result?.session).toBeNull();
    expect(result?.step).toEqual({ verb: 'close', running: false, failed: false });
  });

  it('takes the step from the last call, running included', () => {
    const result = turnBrowser([
      user('go'),
      assistant(
        open({ session: 'docs' }),
        call('browser__agent_browser_fill', { selector: '#q', text: 'aura', session: 'docs' }),
      ),
    ]);
    expect(result?.session).toBe('docs');
    expect(result?.step).toEqual({ verb: 'fill', running: true, failed: false });
  });

  it('has a step but no session while the first call still runs, or when it failed', () => {
    const running = turnBrowser([user('go'), assistant(call('browser__agent_browser_open', {}))]);
    expect(running?.session).toBeNull();
    expect(running?.step).toMatchObject({ running: true, failed: false });
    const failed = turnBrowser([
      user('go'),
      assistant(call('browser__agent_browser_open', {}, 'boom', true)),
    ]);
    expect(failed?.session).toBeNull();
    expect(failed?.step).toMatchObject({ running: false, failed: true });
  });

  it('has a step for arguments that are not JSON', () => {
    const result = turnBrowser([
      user('go'),
      assistant(call('browser__agent_browser_click', 'not json', 'ok')),
    ]);
    expect(result?.step).toEqual({ verb: 'click', running: false, failed: false });
  });

  it('shows nothing for a turn without browser calls', () => {
    expect(turnBrowser([])).toBeNull();
    expect(turnBrowser([assistant({ type: 'text', text: 'hi' })])).toBeNull();
    expect(turn({ type: 'text', text: 'hi' }, call('shell_exec', { cmd: 'ls' }, 'a'), null)).toBe(
      null,
    );
    expect(turnBrowser([user('hi'), { role: 'assistant', content: 'plain text' }])).toBeNull();
  });

  it('reports the site of the last open', () => {
    const result = turnBrowser([user('go'), assistant(open({ url: 'https://www.example.it/x' }))]);
    expect(result?.site).toBe('www.example.it');
    expect(result?.session).toBe('default');
    expect(result?.turnStart).toBe(1);
  });

  it('keeps the site of the last open that has a readable url', () => {
    const result = turnBrowser([
      user('go'),
      assistant(
        open({ url: 'https://first.example/' }),
        open({ url: 'https://second.example/page' }),
        open({ url: 'not a url' }),
      ),
    ]);
    expect(result?.site).toBe('second.example');
  });

  it('has an empty site when the turn never opened a url', () => {
    const result = turnBrowser([
      user('go'),
      assistant(call('browser__agent_browser_snapshot', { session: 'bank' }, 'page')),
    ]);
    expect(result?.site).toBe('');
    expect(result?.session).toBe('bank');
  });

  it('is null for a turn without browser calls', () => {
    expect(turnBrowser([user('hi'), assistant({ type: 'text', text: 'hello' })])).toBeNull();
  });

  it('does not count a tools_profiles call: it lists profiles and opens no browser', () => {
    const profiles = call('browser__agent_browser_tools_profiles', {}, 'core, network');
    expect(turnBrowser([user('go'), assistant(profiles)])).toBeNull();
    const result = turnBrowser([user('go'), assistant(open({ session: 'bank' }), profiles)]);
    expect(result?.session).toBe('bank');
    expect(result?.step.verb).toBe('open');
  });

  it('refuses a name the relay would refuse, and arguments it cannot read', () => {
    expect(turn(open({ session: '../other' }))).toBeNull();
    expect(turn(open({ session: 'x'.repeat(49) }))).toBeNull();
    expect(turn(open({ session: 7 }))).toBeNull();
    expect(turn(open('{"session":'))).toBeNull();
  });
});

describe('turnBrowser site and call', () => {
  const site = (...parts: unknown[]) =>
    turnBrowser([user('go'), assistant(...parts)])?.site ?? null;

  it.each(['chrome-error://chromewebdata/', 'about:blank', 'data:text/html,x', 'file:///etc'])(
    'has no site for %s',
    (url) => {
      expect(site(open({ url }))).toBe('');
    },
  );

  it('reads an address written without its scheme, as the browser does', () => {
    expect(site(open({ url: 'it.wikipedia.org/wiki/Roma' }))).toBe('it.wikipedia.org');
    expect(site(open({ url: 'wikipedia' }))).toBe('');
  });

  it('takes the site of a new tab, and none from an open that failed', () => {
    const tab = call('browser__agent_browser_tab_new', { url: 'https://b.example/' }, 'ok');
    const failed = call('browser__agent_browser_open', { url: 'https://no.example/' }, 'x', true);
    expect(site(open({ url: 'https://a.example/' }), tab, failed)).toBe('b.example');
  });

  it("takes the site of the shown session, not another's", () => {
    expect(
      site(
        open({ url: 'https://a.example/', session: 'a' }),
        open({ url: 'https://b.example/', session: 'b' }),
        call('browser__agent_browser_snapshot', { session: 'a' }, 'page'),
      ),
    ).toBe('a.example');
  });

  it('tells one call of the same step from the next', () => {
    const id = (...parts: unknown[]) => turnBrowser([user('go'), assistant(...parts)])?.callId;
    const scroll = () => call('browser__agent_browser_scroll', {}, 'ok');
    const first = scroll();
    expect(id(first)).toBe(first.toolCallId);
    expect(id(first, scroll())).not.toBe(first.toolCallId);
  });
});

describe('stepWords', () => {
  const step = (verb: string): TurnBrowserStep => ({
    verb,
    running: true,
    failed: false,
  });

  it.each([
    ['opening', ['open', 'tab_new', 'back', 'forward', 'reload']],
    ['reading', ['read', 'snapshot', 'get_text', 'get_url', 'screenshot', 'scroll', 'wait_ms']],
    ['filling', ['fill', 'type', 'select', 'check', 'uncheck', 'press']],
    ['using', ['click', 'eval', 'close', 'tab_switch', 'flow_run', 'something_new']],
  ])('words %s', (words, verbs) => {
    for (const verb of verbs)
      expect(stepWords(step(verb), 'www.example.it')).toEqual({
        key: `browserLive.card.${words}`,
        site: 'example.it',
      });
  });

  it('asks for the words with no site when there is none', () => {
    expect(stepWords(step('open'), '')).toEqual({
      key: 'browserLive.card.openingNowhere',
      site: '',
    });
  });
});

describe('turnBrowser with no page known open', () => {
  const only = (...parts: unknown[]) => turnBrowser([user('go'), assistant(...parts)]);
  const click = (args: object, result?: string, isError?: boolean) =>
    call('browser__agent_browser_click', args, result, isError);

  it("looks at a failed or running call's session, without opening it by itself", () => {
    for (const part of [
      click({ session: 'bank' }, 'stale ref', true),
      click({ session: 'bank' }),
    ]) {
      const found = only(part);
      expect(found?.session).toBeNull();
      expect(found?.view).toBe('bank');
    }
    expect(only(click({}, 'refused', true))?.view).toBe('default');
    expect(only(click({ session: '../x' }, 'x', true))?.view).toBeNull();
  });

  it('looks at nothing for a failed open or new tab, or a close that did not fail', () => {
    for (const verb of ['open', 'tab_new'])
      expect(only(call(`browser__agent_browser_${verb}`, {}, 'boom', true))?.view).toBeNull();
    expect(only(call('browser__agent_browser_close', {}, 'closed'))?.view).toBeNull();
    expect(only(call('browser__agent_browser_close', {}))?.view).toBeNull();
  });

  it('looks at the session a failed close may have left open', () => {
    const found = only(call('browser__agent_browser_close', { session: 'bank' }, 'boom', true));
    expect(found?.session).toBeNull();
    expect(found?.view).toBe('bank');
  });

  it('looks at the session it knows is open before any other', () => {
    const found = only(open({ session: 'docs' }), click({ session: 'broken' }, 'boom', true));
    expect(found?.view).toBe('docs');
  });

  it("takes the session's site from an earlier turn", () => {
    const messages = [
      user('open the bank'),
      assistant(open({ url: 'https://bank.example/', session: 'bank' })),
      assistant(open({ url: 'https://other.example/', session: 'other' })),
      user('read it'),
      assistant(call('browser__agent_browser_snapshot', { session: 'bank' }, 'page')),
    ];
    expect(turnBrowser(messages)?.site).toBe('bank.example');
    const failed = [...messages.slice(0, 4), assistant(click({ session: 'bank' }, 'x', true))];
    expect(turnBrowser(failed)?.site).toBe('bank.example');
  });
});

describe('callSite', () => {
  it("is where the call's session had last been sent when it was made", () => {
    const early = call('browser__agent_browser_snapshot', { session: 'a' }, 'page');
    const late = call('browser__agent_browser_snapshot', { session: 'a' }, 'page');
    const messages = [
      user('go'),
      assistant(open({ url: 'https://one.example/', session: 'a' }), early),
      assistant(open({ url: 'https://two.example/', session: 'a' }), late),
    ];
    expect(callSite(messages, early.toolCallId)).toBe('one.example');
    expect(callSite(messages, late.toolCallId)).toBe('two.example');
    expect(callSite(messages, 'no-such-call')).toBe('');
  });
});

describe('callSite of a call that opens a page', () => {
  it.each(['open', 'tab_new'])('is the address %s tried, failed or not', (verb) => {
    const tried = (url: unknown) =>
      call(`browser__agent_browser_${verb}`, { url, session: 'a' }, 'boom', true);
    const failed = tried('https://www.no.example/x');
    const unreadable = tried('chrome-error://chromewebdata/');
    const messages = [
      user('go'),
      assistant(open({ url: 'https://one.example/', session: 'a' }), failed, unreadable),
    ];
    expect(callSite(messages, failed.toolCallId)).toBe('no.example');
    expect(callSite(messages, unreadable.toolCallId)).toBe('');
  });
});
