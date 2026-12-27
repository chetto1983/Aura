import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { onlineManager, QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { AppShell } from '../AppShell';
import { chooseOption, shownOption } from '../test/chooseOption';
import { MAIN_CHAT } from '../test/mainChat';

vi.mock('../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: false, identityId: 'ada' }),
}));
vi.mock('../onboarding/onboardingApi', () => ({
  fetchOnboardingStatus: () => Promise.resolve({ required: false }),
}));

// The first send of the empty page: it makes the chat, and what the person picked and typed there
// goes with it.
const WAIT = { timeout: 15_000 };
const OTHER = { ...MAIN_CHAT, ID: 'other', Title: 'Trip', Kind: 'chat', ReasoningEffort: 'off' };

let efforts: unknown[] = [];
let runStatus = 200;

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

function stream() {
  const frames = [
    { type: 'RUN_STARTED', threadId: 'made', runId: 'run-1' },
    { type: 'TEXT_MESSAGE_START', messageId: 'a-1' },
    { type: 'TEXT_MESSAGE_CONTENT', messageId: 'a-1', delta: 'Ciao.' },
    { type: 'TEXT_MESSAGE_END', messageId: 'a-1' },
    { type: 'RUN_FINISHED', threadId: 'made', runId: 'run-1', outcome: { type: 'success' } },
  ];
  const body = frames.map((f) => `event: ${f.type}\ndata: ${JSON.stringify(f)}\n\n`).join('');
  return Promise.resolve(
    new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } }),
  );
}

function server(input: RequestInfo | URL, init?: RequestInit) {
  const url = input instanceof Request ? input.url : String(input);
  if (url === '/api/conversations' && init?.method === 'POST') {
    return json({ ...OTHER, ID: 'made', Title: '', ReasoningEffort: '' }, 201);
  }
  if (url === '/agent/run') {
    const sent = JSON.parse(init?.body as string) as { aura?: { effort?: string } };
    efforts.push(sent.aura?.effort);
    return runStatus === 200 ? stream() : json({ error: 'no' }, runStatus);
  }
  if (url === '/api/composer/reasoning-capabilities') {
    return json({ levels: ['auto', 'off', 'high'], default: 'auto', detected: true });
  }
  if (url.startsWith('/threads/')) return json({ type: 'MESSAGES_SNAPSHOT', messages: [] });
  if (url === '/api/conversations/other') return json(OTHER);
  if (/^\/api\/conversations(\?|$)/.test(url)) return json([MAIN_CHAT, OTHER]);
  if (url.startsWith('/api/conversations/')) return json({}, 404);
  if (url.includes('/api/approvals')) return json([]);
  return json({ ok: true, ready: true, deps: {} });
}

function cockpit(address: string) {
  const router = createMemoryRouter(
    [
      { path: '/c/:id', element: <AppShell /> },
      { path: '/*', element: <AppShell /> },
    ],
    { initialEntries: [address] },
  );
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

const field = () => screen.findByRole<HTMLTextAreaElement>('textbox', { name: 'Ask Aura' }, WAIT);
async function send(text: string) {
  const box = await field();
  fireEvent.change(box, { target: { value: text } });
  fireEvent.keyDown(box, { key: 'Enter', code: 'Enter' });
}

describe('AppShell — the first send of the empty page', () => {
  beforeEach(() => {
    localStorage.clear();
    efforts = [];
    runStatus = 200;
    vi.stubGlobal('fetch', vi.fn(server));
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    onlineManager.setOnline(true);
  });

  it('keeps the effort picked there on the chat it makes, and another chat keeps its own', async () => {
    const router = cockpit('/new');
    await field();
    await chooseOption('Reasoning effort', 'High');
    await send('first');
    await screen.findByText('Ciao.', {}, WAIT);
    expect(router.state.location.pathname).toBe('/c/made');
    expect(shownOption('Reasoning effort')).toBe('High');
    await send('second');
    await waitFor(() => {
      expect(efforts).toEqual(['high', 'high']);
    });
    fireEvent.click(screen.getByRole('button', { name: 'Trip' }));
    await waitFor(() => {
      expect(shownOption('Reasoning effort')).toBe('Off');
    });
  }, 40_000);

  it('shows another chat its own effort after one was picked on the empty page', async () => {
    cockpit('/new');
    await field();
    await chooseOption('Reasoning effort', 'High');
    fireEvent.click(await screen.findByRole('button', { name: 'Trip' }));
    await waitFor(() => {
      expect(shownOption('Reasoning effort')).toBe('Off');
    });
  }, 40_000);

  it('gives the text back to the empty page when the run is not taken', async () => {
    runStatus = 500;
    const router = cockpit('/new');
    await send('do not lose me');
    await waitFor(() => {
      expect(efforts).toHaveLength(1);
    }, WAIT);
    await waitFor(async () => {
      expect(router.state.location.pathname).toBe('/new');
      expect((await field()).value).toBe('do not lose me');
    }, WAIT);
    // Nothing of the refused run is left on the empty page.
    await waitFor(() => {
      expect(document.querySelector('[data-thread-viewport]')?.textContent).not.toContain(
        'do not lose me',
      );
    });
    expect(screen.queryByText('no')).toBeNull();
  }, 40_000);

  it('says offline that the chats did not load, and offers to try again', async () => {
    onlineManager.setOnline(false);
    cockpit('/');
    expect(await screen.findByRole('button', { name: 'Retry' }, WAIT)).toBeTruthy();
    expect(screen.getByText("Couldn't load your chats.")).toBeTruthy();
  }, 30_000);
});
