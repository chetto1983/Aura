import { listen } from './callback-listener.mjs';
import { execFile } from 'node:child_process';
import { rm } from 'node:fs/promises';
import readline from 'node:readline';
import { setTimeout as sleep } from 'node:timers/promises';

const session = process.argv[2] ?? '';
if (!/^chatgpt-[a-f0-9]{24}$/.test(session)) process.exit(2);
const profile = `/tmp/.aura-chatgpt-profile-${session}`;
const emit = (value) => process.stdout.write(`${JSON.stringify(value)}\n`);
let closing;
let expectedState;
let server;
let redirectURI;
let devtools;
let send;
// The browser's tabs by target id, each with the DevTools session attached to it.
const tabs = new Map();
const children = new Set();

const browser = (...args) => new Promise((resolve, reject) => {
  const child = execFile('agent-browser', [
    '--session', session, '--profile', profile, '--restore-save', 'never', ...args,
  ], {
    timeout: args[0] === 'close' ? 4000 : 35000,
    maxBuffer: 4096,
    env: { ...process.env, AGENT_BROWSER_AUTOSAVE_INTERVAL_MS: '0' },
  }, (err, stdout) => {
    children.delete(child);
    if (err) reject(new Error('browser_unavailable'));
    else resolve(stdout.trim());
  });
  children.add(child);
});

// A passkey request opens Chrome's own dialog, which the live view's page stream never shows,
// and while it is up the page takes no click or key: OpenAI's passkey challenge froze with "Try
// another method" dead (prd.md §6, 2026-10-06). Nothing in the box could answer it anyway. With
// the DevTools WebAuthn domain on and its UI off there is no dialog: the request fails at its
// timeout, as on a machine without passkeys, and the page stays usable meanwhile. The override
// lasts as long as this connection, so it stays open until close() ends the login.
const disablePasskeyDialog = async () => {
  const endpoint = await browser('get', 'cdp-url');
  if (!/^ws:\/\/127\.0\.0\.1:\d{1,5}\/devtools\/browser\/[a-f0-9-]{36}$/.test(endpoint)) {
    throw new Error('invalid_devtools');
  }
  const socket = new WebSocket(endpoint);
  devtools = socket;
  await new Promise((resolve, reject) => {
    socket.onopen = resolve;
    socket.onerror = () => reject(new Error('devtools_unreachable'));
  });
  const replies = new Map();
  socket.onclose = () => {
    // Nobody will answer what is still asked, and a page may be: Page.navigate has no time limit.
    for (const reply of replies.values()) reply({ error: true });
    if (!closing) { emit({ type: 'error' }); void close(); }
  };
  let id = 0;
  socket.onmessage = (event) => {
    const message = JSON.parse(event.data);
    replies.get(message.id)?.(message);
    replies.delete(message.id);
  };
  send = (method, params, sessionId) => new Promise((resolve, reject) => {
    if (closing) { reject(new Error('closed')); return; }
    id += 1;
    replies.set(id, (message) => (message.error ? reject(new Error('devtools_refused')) : resolve(message.result)));
    socket.send(JSON.stringify({ id, method, params, sessionId }));
  });
  const { targetInfos } = await send('Target.getTargets', {});
  const pages = targetInfos.filter((target) => target.type === 'page');
  if (pages.length === 0) throw new Error('no_tab');
  for (const page of pages) {
    const { sessionId } = await send('Target.attachToTarget', { targetId: page.targetId, flatten: true });
    await send('WebAuthn.enable', { enableUI: false }, sessionId);
    tabs.set(page.targetId, sessionId);
  }
};

// agent-browser's `open` answers at the page's load event, which OpenAI's page reached after 4.6 s,
// 11.1 s and not within 25 s while its picture was already there (2026-12-31). Page.navigate
// answers when the page commits, or says why it did not in errorText (the protocol's Page domain).
// Chrome has more tabs than agent-browser's: the live view shows the one agent-browser calls
// active. Asking for it is also a command, and only commands and the viewer's input start the
// daemon's idle time again, which a browser prepared some minutes ago has nearly used up.
//
// OpenAI at times leaves the request without an answer, on a line that answers every other one at
// once: 2 starts of 6 on the lab VM (2026-12-31). So it is asked up to three times, and the last
// one has whatever is left of the start's own limit. Chrome drops a navigation to the address it
// is already waiting for, so the first is stopped; it then answers net::ERR_ABORTED to its own id.
const TRY_MS = 5000;
const openPage = async (url) => {
  const { data } = JSON.parse(await browser('tab', 'list', '--json'));
  const sessionId = tabs.get(data.tabs.find((tab) => tab.active)?.targetId);
  if (!sessionId) throw new Error('no_tab');
  for (let left = 2; ; left -= 1) {
    const page = send('Page.navigate', { url }, sessionId);
    const answer = await (left > 0 ? Promise.race([page, sleep(TRY_MS, undefined, { ref: false })]) : page);
    if (answer && !answer.errorText) return;
    if (left === 0) throw new Error('navigation_failed');
    await send('Page.stopLoading', {}, sessionId);
  }
};

const close = () => {
  if (closing) return closing;
  closing = (async () => {
    for (const child of children) child.kill('SIGTERM');
    server?.closeAllConnections();
    server?.close();
    devtools?.close();
    try { await browser('close'); } catch { emit({ type: 'cleanup_error' }); }
    try { await rm(profile, { recursive: true, force: true }); }
    catch { emit({ type: 'cleanup_error' }); }
    process.exitCode = 0;
  })();
  return closing;
};
for (const signal of ['SIGTERM', 'SIGINT']) process.on(signal, () => { void close(); });
({ server, redirectURI } = await listen({ path: '/auth/callback', expectedState: () => expectedState, emit }));
server.on('error', () => { emit({ type: 'error' }); void close(); });
emit({ type: 'listening', redirect_uri: redirectURI });
const input = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
input.on('close', () => { void close(); });
const deadline = setTimeout(() => { input.close(); void close(); }, 600000);
try {
  // A bare `open` relaunches the browser it has just started: 2.3-3.2 s instead of 0.8 s.
  await browser('open', 'about:blank');
  await disablePasskeyDialog();
  if (closing) throw new Error('closed');
  emit({ type: 'ready' });
  for await (const line of input) {
    if (closing) break;
    const command = JSON.parse(line);
    if (command.type !== 'navigate' || expectedState) throw new Error('invalid_command');
    const url = new URL(command.url);
    if (url.origin !== 'https://auth.openai.com' || url.pathname !== '/api/accounts/authorize' ||
        url.username || url.password || url.hash ||
        url.searchParams.get('redirect_uri') !== redirectURI || !url.searchParams.get('state')) {
      throw new Error('invalid_authorization');
    }
    expectedState = url.searchParams.get('state');
    // The sign-in has its ten minutes from here, not from when its browser was prepared.
    deadline.refresh();
    await openPage(url.href);
    if (!closing) emit({ type: 'navigated' });
  }
} catch { emit({ type: 'error' }); }
finally { clearTimeout(deadline); await close(); }
