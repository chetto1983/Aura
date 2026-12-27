import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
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

// A file on the box is ready at once: the upload is the adapter's business, not this page's.
vi.mock('../chat/attachments/auraAttachmentAdapter', () => ({
  createAuraAttachmentAdapter: () => ({
    accept: 'application/pdf',
    // eslint-disable-next-line @typescript-eslint/require-await
    async *add({ file }: { file: File }) {
      yield {
        id: 'asset-1',
        type: 'document',
        name: file.name,
        contentType: file.type,
        file,
        status: { type: 'requires-action', reason: 'composer-send' },
      };
    },
    send: (attachment: unknown) =>
      Promise.resolve({ ...(attachment as object), status: { type: 'complete' }, content: [] }),
    remove: () => Promise.resolve(),
    assetFor: () => ({ id: 'asset-1', file_name: 'manual.pdf', status: 'complete' }),
  }),
}));

let runs: { thread: string; effort?: string; files?: string[] }[] = [];
let posts = 0;
let runStatus = 200;
let createStatus = 201;
/** The creation answers when this resolves. */
let creation: Promise<void> | undefined;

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
    posts += 1;
    const made = { ...OTHER, ID: 'made', Title: '', ReasoningEffort: '' };
    if (creation !== undefined) return creation.then(() => json(made, 201));
    return createStatus === 201 ? json(made, 201) : json({ error: 'no room' }, createStatus);
  }
  if (url === '/agent/run') {
    const sent = JSON.parse(init?.body as string) as {
      threadId: string;
      aura?: { effort?: string; attachment_ids?: string[] };
    };
    runs.push({
      thread: sent.threadId,
      ...(sent.aura?.effort ? { effort: sent.aura.effort } : {}),
      ...(sent.aura?.attachment_ids ? { files: sent.aura.attachment_ids } : {}),
    });
    return runStatus === 200 ? stream() : json({ error: 'agent is away' }, runStatus);
  }
  if (url === '/api/composer/reasoning-capabilities') {
    return json({ levels: ['auto', 'off', 'high'], default: 'auto', detected: true });
  }
  if (url.startsWith('/threads/')) {
    const messages = url.includes('/other/')
      ? [{ id: 'm-1', role: 'assistant', content: 'The train is at nine.' }]
      : [];
    return json({ type: 'MESSAGES_SNAPSHOT', messages });
  }
  if (url === '/api/conversations/other') return json(OTHER);
  if (/^\/api\/conversations(\?|$)/.test(url)) return json([MAIN_CHAT, OTHER]);
  if (url.startsWith('/api/conversations/')) return json({}, 404);
  if (url.includes('/api/approvals')) return json([]);
  return json({ ok: true, ready: true, deps: {} });
}

function cockpit(...entries: string[]) {
  const router = createMemoryRouter(
    [
      { path: '/c/:id', element: <AppShell /> },
      { path: '/*', element: <AppShell /> },
    ],
    { initialEntries: entries, initialIndex: entries.length - 1 },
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
    runs = [];
    posts = 0;
    runStatus = 200;
    createStatus = 201;
    creation = undefined;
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
      expect(runs.map((run) => run.effort)).toEqual(['high', 'high']);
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

  it('keeps a refused first send in its chat, with the reason, and tries again there', async () => {
    runStatus = 503;
    const router = cockpit('/c/other', '/new');
    await field();
    await chooseOption('Reasoning effort', 'High');
    await send('do not lose me');
    expect(await screen.findByText(/agent is away/, {}, WAIT)).toBeTruthy();
    await waitFor(async () => {
      expect((await field()).value).toBe('do not lose me');
    });
    expect(router.state.location.pathname).toBe('/c/made');
    expect(shownOption('Reasoning effort')).toBe('High');
    // Still there once the page has settled on the chat: nothing reads it again and wipes it.
    await act(() => new Promise((resolve) => setTimeout(resolve, 200)));
    expect(screen.getByText(/agent is away/)).toBeTruthy();
    runStatus = 200;
    await send('do not lose me');
    await screen.findByText('Ciao.', {}, WAIT);
    expect(posts).toBe(1);
    expect(runs).toEqual([
      { thread: 'made', effort: 'high' },
      { thread: 'made', effort: 'high' },
    ]);
    await act(() => router.navigate(-1));
    expect(router.state.location.pathname).not.toBe('/c/made');
  }, 40_000);

  it('stays on the empty page when no chat can be made, and tries again there', async () => {
    createStatus = 500;
    const router = cockpit('/c/other', '/new');
    await field();
    await chooseOption('Reasoning effort', 'High');
    await send('do not lose me');
    expect(await screen.findByText(/Something went wrong/, {}, WAIT)).toBeTruthy();
    await waitFor(async () => {
      expect((await field()).value).toBe('do not lose me');
    });
    expect(router.state.location.pathname).toBe('/new');
    expect(shownOption('Reasoning effort')).toBe('High');
    expect(runs).toEqual([]);
    await act(() => router.navigate(-1));
    expect(router.state.location.pathname).toBe('/c/other');
    await act(() => router.navigate(1));
    createStatus = 201;
    await send('do not lose me');
    await screen.findByText('Ciao.', {}, WAIT);
    expect(router.state.location.pathname).toBe('/c/made');
    expect(runs.map((run) => run.thread)).toEqual(['made']);
  }, 40_000);

  it('shows nothing of another chat in a chat made while the person moved there', async () => {
    let made: () => void = () => undefined;
    creation = new Promise<void>((resolve) => {
      made = resolve;
    });
    const router = cockpit('/new');
    await send('first');
    await waitFor(() => {
      expect(posts).toBe(1);
    });
    await act(() => router.navigate('/c/other'));
    await screen.findByText('The train is at nine.', {}, WAIT);
    await act(async () => {
      made();
      await creation;
    });
    await act(() => router.navigate('/c/made'));
    await waitFor(() => {
      expect(screen.queryByText('The train is at nine.')).toBeNull();
    });
    expect(runs).toEqual([]);
    expect((await field()).value).toBe('first');
  });

  it('keeps a refused send’s file on its turn, as any chat does', async () => {
    runStatus = 503;
    cockpit('/new');
    fireEvent.paste(await field(), {
      clipboardData: { files: [new File(['x'], 'manual.pdf', { type: 'application/pdf' })] },
    });
    expect(await screen.findByText('manual.pdf')).toBeTruthy();
    await send('read it');
    expect(await screen.findByText(/agent is away/, {}, WAIT)).toBeTruthy();
    expect(screen.getByText('manual.pdf')).toBeTruthy();
    expect(runs).toEqual([{ thread: 'made', files: ['asset-1'] }]);
    await waitFor(async () => {
      expect((await field()).value).toBe('read it');
    });
    await act(() => new Promise((resolve) => setTimeout(resolve, 200)));
    expect(screen.getByText(/agent is away/)).toBeTruthy();
    expect(screen.getByText('manual.pdf')).toBeTruthy();
  }, 40_000);

  it('says offline that the chats did not load, and offers to try again', async () => {
    onlineManager.setOnline(false);
    cockpit('/');
    expect(await screen.findByRole('button', { name: 'Retry' }, WAIT)).toBeTruthy();
    expect(screen.getByText("Couldn't load your chats.")).toBeTruthy();
  }, 30_000);
});
