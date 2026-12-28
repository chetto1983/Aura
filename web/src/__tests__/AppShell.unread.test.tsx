import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { AppShell } from '../AppShell';
import '../i18n/i18n';
import { PHONE_QUERY } from '../shell/breakpoints';
import { switchableMatchMedia } from '../test/mediaQuery';

// Where the dot of a chat where Aura wrote stands in the shell: the chat on screen has none, and any
// other page is not that chat.

vi.mock('../chat/ExternalStoreChat', () => ({ ExternalStoreChat: () => <div>the chat</div> }));
vi.mock('../documents/DocumentsSurface', () => ({ default: () => <div>documents page</div> }));
vi.mock('../onboarding/onboardingApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../onboarding/onboardingApi')>()),
  fetchOnboardingStatus: vi.fn(() =>
    Promise.resolve({ required: false, completed: true, skipped: false, routeRequired: false }),
  ),
}));

let unread: string[];

const conversation = (id: string, title: string) => ({
  ID: id,
  Title: title,
  TitleSet: true,
  Status: 'active',
  CreatedAt: '2026-12-27T00:00:00Z',
  TotalInputTokens: 0,
  TotalOutputTokens: 0,
  TotalCachedTokens: 0,
  TotalCostUSD: 0,
  Unread: unread.includes(id),
});

beforeEach(() => {
  localStorage.clear();
  unread = [];
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function open(entry: string, phone: boolean) {
  vi.stubGlobal('matchMedia', switchableMatchMedia(phone, PHONE_QUERY).matchMedia);
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = new URL(input instanceof Request ? input.url : String(input), 'http://cockpit');
      const routes: Record<string, unknown> = {
        '/api/me': { identity_id: 'local', capabilities: ['identity.create', 'agent.run'] },
        '/api/conversations': [conversation('c1', 'Offerta quadri'), conversation('c2', 'Fattura')],
        '/api/conversations/c1': conversation('c1', 'Offerta quadri'),
        '/api/conversations/c1/rot-events': [],
        '/api/activity': { timeZone: 'UTC', upcoming: [], days: [] },
        '/api/approvals': [],
        '/api/approvals/grants': [],
        '/api/message-drafts/pending': [],
        '/api/mail-follows': [],
        '/api/voice/capabilities': { tts: true, stt: true },
      };
      const body = routes[url.pathname] ?? { ok: true, ready: true, deps: {} };
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
    }),
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const router = createMemoryRouter(
    ['/c/:id', '/*'].map((path) => ({ path, element: <AppShell /> })),
    { initialEntries: [entry] },
  );
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
}

const NEW = { name: 'Menu, New' };

it('dots the phone’s menu button and the row in its drawer, for another chat', async () => {
  unread = ['c1', 'c2'];
  open('/c/c1', true);
  fireEvent.click(await screen.findByRole('button', NEW));
  const drawer = within(screen.getByRole('dialog', { name: 'Aura' }));
  expect(await drawer.findByRole('button', { name: 'Fattura', description: /New/ })).toBeTruthy();
  expect(drawer.getAllByTestId('unread-dot')).toHaveLength(1);
});

it.each([
  ['the chat with the dot', '/c/c1', 0],
  ['another page', '/documents', 1],
])('on %s the phone’s menu button counts it only when it is not on screen', async (_, at, dots) => {
  unread = ['c1'];
  open(at, true);
  await screen.findByText(dots === 0 ? 'the chat' : 'documents page');
  if (dots === 1) await screen.findByRole('button', NEW);
  fireEvent.click(screen.getByRole('button', { name: dots === 0 ? 'Menu' : 'Menu, New' }));
  const drawer = within(screen.getByRole('dialog', { name: 'Aura' }));
  await drawer.findByRole('button', { name: 'Fattura' });
  // The row's, and the menu button's behind the drawer.
  expect(screen.queryAllByTestId('unread-dot')).toHaveLength(dots);
  expect(screen.queryAllByTestId('menu-dot')).toHaveLength(dots);
});

it('dots the list of the wide page, the chat on screen apart', async () => {
  unread = ['c1', 'c2'];
  open('/c/c1', false);
  expect(await screen.findByRole('button', { name: 'Fattura', description: /New/ })).toBeTruthy();
  expect(screen.getAllByTestId('unread-dot')).toHaveLength(1);
});
