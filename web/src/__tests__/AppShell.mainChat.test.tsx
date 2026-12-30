import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../i18n/i18n';
import { AppShell } from '../AppShell';
import { writeUnsent } from '../chat/unsentText';
import { pickFromListMenu } from '../test/listMenu';

vi.mock('../activity/ActivityPanel', () => import('@/test/activityPanelStub'));
vi.mock('../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: false, identityId: 'ada' }),
}));
vi.mock('../onboarding/onboardingApi', () => ({
  fetchOnboardingStatus: () => Promise.resolve({ required: false }),
}));

const WAIT = { timeout: 15_000 };

function row(ID: string, Title: string, Kind = 'chat') {
  return { ID, Title, TitleSet: true, Status: 'active', Kind, CreatedAt: '2026-12-27T08:00:00Z' };
}

let rows = [row('main-1', 'Aura', 'main')];
let listStatus = 200;
let calls: string[] = [];
let made: ReturnType<typeof row> | undefined;

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }));

function stream(threadId: string) {
  const frames = [
    { type: 'RUN_STARTED', threadId, runId: 'run-1' },
    { type: 'TEXT_MESSAGE_START', messageId: 'a-1' },
    { type: 'TEXT_MESSAGE_CONTENT', messageId: 'a-1', delta: 'Ciao.' },
    { type: 'TEXT_MESSAGE_END', messageId: 'a-1' },
    { type: 'RUN_FINISHED', threadId, runId: 'run-1', outcome: { type: 'success' } },
  ];
  const body = frames.map((f) => `event: ${f.type}\ndata: ${JSON.stringify(f)}\n\n`).join('');
  return Promise.resolve(
    new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } }),
  );
}

function server(input: RequestInfo | URL, init?: RequestInit) {
  const url = input instanceof Request ? input.url : String(input);
  const method = init?.method ?? 'GET';
  calls.push(`${method} ${url}`);
  if (url === '/api/conversations' && method === 'POST') {
    made = row('made', 'Made');
    return json(made, 201);
  }
  if (url === '/agent/run') {
    // The server lists a chat once it has a turn.
    if (made !== undefined) rows = [...rows, made];
    return stream('made');
  }
  if (url === '/threads/made/messages?from=1') {
    return json({
      type: 'MESSAGES_SNAPSHOT',
      messages: [
        { id: 'h-0', role: 'user', content: 'hello' },
        { id: 'h-1', role: 'assistant', content: 'Ciao.' },
      ],
    });
  }
  if (url === '/threads/main-1/messages?turns=60') {
    return json({
      type: 'MESSAGES_SNAPSHOT',
      messages: [{ id: 'm-0', role: 'user', content: 'main history' }],
    });
  }
  const one = /^\/api\/conversations\/([^/?]+)$/.exec(url)?.[1];
  if (one !== undefined && method === 'DELETE') {
    rows = rows.filter((r) => r.ID !== one);
    return Promise.resolve(new Response(null, { status: 204 }));
  }
  if (one !== undefined) {
    const found = rows.find((r) => r.ID === one);
    return found === undefined ? json({}, 404) : json(found);
  }
  if (url.startsWith('/api/conversations?') || url === '/api/conversations') {
    return json(rows, listStatus);
  }
  if (url.includes('/title')) return json({}, 404);
  if (url.includes('/api/approvals') || url.includes('/rot-events')) return json([]);
  return json({ ok: true, ready: true, deps: {} });
}

function cockpit(address: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const router = createMemoryRouter(
    [
      { path: '/c/:id', element: <AppShell /> },
      { path: '/*', element: <AppShell /> },
    ],
    { initialEntries: [address] },
  );
  const view = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { router, close: view.unmount };
}

const field = () => screen.findByRole<HTMLTextAreaElement>('textbox', { name: 'Ask Aura' }, WAIT);
const at = (router: ReturnType<typeof cockpit>['router']) => router.state.location.pathname;
const posts = () => calls.filter((c) => c === 'POST /api/conversations').length;
const startNew = () => {
  const [button] = screen.getAllByRole('button', { name: 'New chat' });
  if (button === undefined) throw new Error('no way to a new chat');
  fireEvent.click(button);
};
const send = (box: HTMLElement, text: string) => {
  fireEvent.change(box, { target: { value: text } });
  fireEvent.keyDown(box, { key: 'Enter', code: 'Enter' });
};

describe('AppShell — the main chat', () => {
  beforeEach(() => {
    localStorage.clear();
    rows = [row('main-1', 'Aura', 'main'), row('one', 'Offer'), row('two', 'Trip')];
    listStatus = 200;
    calls = [];
    made = undefined;
    vi.stubGlobal('fetch', vi.fn(server));
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('is what Aura opens on, at /', async () => {
    const { router } = cockpit('/');
    expect(await screen.findByText('main history', {}, WAIT)).toBeTruthy();
    expect(at(router)).toBe('/');
    const main = screen.getByRole('button', { name: 'Main chat' });
    expect(main.getAttribute('aria-current')).toBe('true');
    expect(posts()).toBe(0);
  }, 20_000);

  it('opens by its own address too', async () => {
    cockpit('/c/main-1');
    expect(await screen.findByText('main history', {}, WAIT)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Main chat' }).getAttribute('aria-current')).toBe(
      'true',
    );
  }, 20_000);

  it('is not shared whole, and the other chats are', async () => {
    const { router } = cockpit('/');
    await screen.findByText('main history', {}, WAIT);
    const share = () => screen.queryByRole('button', { name: 'Share conversation' });
    expect(share()).toBeNull();
    expect(screen.getByRole('button', { name: 'Toggle the artifacts panel' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Offer' }));
    await waitFor(() => {
      expect(share()).not.toBeNull();
    });
    expect(at(router)).toBe('/c/one');
    fireEvent.click(screen.getByRole('button', { name: 'Main chat' }));
    await waitFor(() => {
      expect(share()).toBeNull();
    });
  }, 20_000);

  const shareButton = () => screen.queryByRole('button', { name: 'Share conversation' });

  const headerDrawn = () =>
    screen.findByRole('button', { name: 'Toggle the artifacts panel' }, WAIT);

  it('offers no sharing while the list of chats is being read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : String(input);
        if (url === '/api/conversations' || url.startsWith('/api/conversations?'))
          return new Promise<Response>(() => undefined);
        return server(input, init);
      }),
    );
    cockpit('/c/main-1');
    await headerDrawn();
    expect(shareButton()).toBeNull();
  }, 20_000);

  it('offers no sharing when the list of chats cannot be read', async () => {
    listStatus = 500;
    cockpit('/c/main-1');
    await headerDrawn();
    await waitFor(() => {
      expect(calls).toContain('GET /api/conversations');
    });
    // Time for the failure to reach the page.
    await act(() => new Promise((resolve) => setTimeout(resolve, 300)));
    expect(shareButton()).toBeNull();
  }, 20_000);

  it('closes the share box of a chat that is left, and opens it for no other', async () => {
    const { router } = cockpit('/');
    fireEvent.click(await screen.findByRole('button', { name: 'Offer' }, WAIT));
    fireEvent.click(await screen.findByRole('button', { name: 'Share conversation' }, WAIT));
    expect(await screen.findByRole('dialog', {}, WAIT)).toBeTruthy();
    await act(() => router.navigate(-1));
    expect(at(router)).toBe('/');
    expect(screen.queryByRole('dialog')).toBeNull();
    fireEvent.click(await screen.findByRole('button', { name: 'Trip' }, WAIT));
    await screen.findByRole('button', { name: 'Share conversation' }, WAIT);
    expect(screen.queryByRole('dialog')).toBeNull();
  }, 20_000);

  it('gives an empty page at /new, which becomes a chat with its first message', async () => {
    const { router } = cockpit('/');
    await field();
    startNew();
    startNew();
    await waitFor(() => {
      expect(at(router)).toBe('/new');
    });
    expect(screen.queryByText('main history')).toBeNull();
    expect(posts()).toBe(0);
    const box = await field();
    send(box, 'hello');
    await screen.findByText('Ciao.', {}, WAIT);
    expect(at(router)).toBe('/c/made');
    expect(screen.getByText('hello')).toBeTruthy();
    expect(await screen.findByRole('button', { name: 'Made' }, WAIT)).toBeTruthy();
    expect(posts()).toBe(1);
  }, 20_000);

  it('makes one chat when a second message is sent before the first has made it', async () => {
    let answer: () => void = () => {
      throw new Error('no chat was asked for');
    };
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const reply = server(input, init);
        if (init?.method !== 'POST' || input !== '/api/conversations') return reply;
        return new Promise<Response>((resolve) => {
          answer = () => {
            resolve(reply);
          };
        });
      }),
    );
    const { router } = cockpit('/new');
    const box = await field();
    send(box, 'first');
    await waitFor(() => {
      expect(posts()).toBe(1);
    });
    send(await field(), 'second');
    await new Promise((resolve) => setTimeout(resolve, 100));
    expect(posts()).toBe(1);
    act(() => {
      answer();
    });
    await waitFor(() => {
      expect(at(router)).toBe('/c/made');
    });
    expect(posts()).toBe(1);
    // The second is not lost: it is in the box, or refused with its text kept.
    expect(document.body.textContent + (await field()).value).toContain('second');
  }, 20_000);

  it('keeps an empty page, and its text, across a reload', async () => {
    writeUnsent('new.ada', 'typed before the update');
    const { router } = cockpit('/new');
    expect((await field()).value).toBe('typed before the update');
    expect(at(router)).toBe('/new');
    expect(posts()).toBe(0);
  }, 20_000);

  it('comes back after the open chat is deleted', async () => {
    const { router } = cockpit('/c/one');
    await field();
    await screen.findByRole('button', { name: 'Offer' }, WAIT);
    pickFromListMenu('Select conversations');
    // The main chat cannot be picked.
    expect(screen.queryByRole('checkbox', { name: /Main chat/ })).toBeNull();
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select all listed conversations' }));
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
    const dialog = await screen.findByRole('dialog', {}, WAIT);
    fireEvent.click(within(dialog).getByRole('button', { name: /Delete/ }));
    await waitFor(() => {
      expect(at(router)).toBe('/');
    });
    expect(await screen.findByText('main history', {}, WAIT)).toBeTruthy();
    expect(calls.filter((c) => c.startsWith('DELETE'))).toEqual([
      'DELETE /api/conversations/one',
      'DELETE /api/conversations/two',
    ]);
  }, 30_000);

  it('says that the list failed, offers a retry, and starts no chat', async () => {
    listStatus = 500;
    cockpit('/');
    const retry = await screen.findByRole('button', { name: 'Retry' }, WAIT);
    expect(screen.queryByRole('textbox', { name: 'Ask Aura' })).toBeNull();
    listStatus = 200;
    fireEvent.click(retry);
    expect(await screen.findByText('main history', {}, WAIT)).toBeTruthy();
    expect(posts()).toBe(0);
  }, 20_000);

  it('takes the place of a remembered chat that is gone', async () => {
    localStorage.setItem('aura.shell.conversation.ada', 'deleted-elsewhere');
    const { router } = cockpit('/documents');
    await waitFor(() => {
      expect(calls).toContain('GET /api/conversations/deleted-elsewhere');
    });
    fireEvent.click(await screen.findByRole('button', { name: 'Chat' }));
    await waitFor(() => {
      expect(at(router)).toBe('/');
    });
  }, 20_000);

  it('goes Back and Forward across /, /new and a chat', async () => {
    const { router } = cockpit('/');
    await field();
    startNew();
    fireEvent.click(await screen.findByRole('button', { name: 'Offer' }, WAIT));
    await waitFor(() => {
      expect(at(router)).toBe('/c/one');
    });
    await router.navigate(-1);
    await waitFor(() => {
      expect(at(router)).toBe('/new');
    });
    await router.navigate(-1);
    await waitFor(() => {
      expect(at(router)).toBe('/');
    });
    expect(await screen.findByText('main history', {}, WAIT)).toBeTruthy();
    await router.navigate(2);
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Offer' }).getAttribute('aria-current')).toBe(
        'true',
      );
    });
  }, 30_000);
});
