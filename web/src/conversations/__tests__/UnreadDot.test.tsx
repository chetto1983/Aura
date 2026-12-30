import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, render, renderHook, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';
import i18n from '../../i18n/i18n';
import { ConversationSidebar } from '../ConversationSidebar';
import { seeConversation, useAnyUnread, type Conversation } from '../useConversations';

const chat = (ID: string, Title: string, over: Partial<Conversation> = {}): Conversation => ({
  ID,
  Title,
  TitleSet: true,
  IdentityID: 'op-1',
  Status: 'active',
  Model: 'm',
  TotalInputTokens: 0,
  TotalOutputTokens: 0,
  TotalCachedTokens: 0,
  TotalCostUSD: 0,
  CreatedAt: '2026-12-27T10:00:00Z',
  LastActiveAt: '2026-12-27T10:00:00Z',
  ...over,
});

/** The server's side: which chats are unread, and what it was told. */
let unread: Set<string>;
/** The secondary chats, the one written to last first. */
let secondary: Conversation[];
let down: boolean;
let lists: number;
let told: { url: string; body: unknown }[];
let visibility: DocumentVisibilityState;

const POLL = 10_000;
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  unread = new Set();
  secondary = [chat('c-1', 'Offerta quadri'), chat('c-2', 'Fattura')];
  down = false;
  lists = 0;
  told = [];
  visibility = 'visible';
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        told.push({ url, body: JSON.parse(init.body as string) });
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      lists += 1;
      if (down) return Promise.resolve(new Response('', { status: 502 }));
      const rows = [
        chat('main-1', 'Aura', { Kind: 'main' }),
        chat('tg', 'x', { Channel: 'telegram' }),
        ...secondary,
      ].map((row) => (unread.has(row.ID) ? { ...row, Unread: true } : row));
      return Promise.resolve(new Response(JSON.stringify(rows), { status: 200 }));
    }),
  );
});

afterEach(async () => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

function mount(onScreenId = '') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>{children}</MemoryRouter>
    </QueryClientProvider>
  );
  render(
    <ConversationSidebar
      activeId={onScreenId}
      onScreenId={onScreenId}
      onSelect={() => undefined}
      onOpenHit={() => undefined}
      onNew={() => undefined}
    />,
    { wrapper },
  );
  return { client, wrapper };
}

/** The rows with a dot, as a screen reader tells them from the others. */
const dotted = () =>
  screen
    .getAllByRole('button')
    .filter(
      (button) =>
        button
          .getAttribute('aria-describedby')
          ?.split(' ')
          .some((id) => document.getElementById(id)?.textContent === 'New') === true,
    )
    .map((button) => button.getAttribute('aria-label'));

describe('the dot of a chat where Aura wrote', () => {
  it('comes by itself on every kind of row, and on none that was looked at', async () => {
    mount();
    await screen.findByText('Fattura');
    expect(screen.queryByTestId('unread-dot')).toBeNull();

    unread = new Set(['main-1', 'tg', 'c-1']);
    await pass(POLL);
    expect(dotted()).toEqual(['Main chat', 'Telegram', 'Offerta quadri']);
    expect(screen.getAllByTestId('unread-dot')).toHaveLength(3);
    // The time of last use is still said.
    const row = screen.getByRole('button', { name: 'Offerta quadri' });
    expect(row.getAttribute('aria-describedby')?.split(' ')).toHaveLength(2);
  });

  it('is not on the chat on screen', async () => {
    unread = new Set(['c-1', 'c-2']);
    mount('c-1');
    await screen.findByText('Fattura');
    expect(dotted()).toEqual(['Fattura']);
  });

  it('goes at once when the chat is looked at here, and with the next look when it was elsewhere', async () => {
    unread = new Set(['c-1', 'c-2']);
    const { client } = mount();
    await screen.findByText('Fattura');
    await seeConversation(client, 'c-1', 7);
    await pass(1);
    expect(told).toEqual([{ url: '/api/conversations/c-1/seen', body: { seq: 7 } }]);
    expect(dotted()).toEqual(['Fattura']);

    unread = new Set();
    await pass(POLL);
    expect(dotted()).toEqual([]);
  });

  it('is asked for only by a page in front', async () => {
    mount();
    await screen.findByText('Fattura');
    visibility = 'hidden';
    const before = lists;
    await pass(5 * POLL);
    expect(lists).toBe(before);
  });

  it('does not take the list away when a look fails', async () => {
    unread = new Set(['c-1']);
    mount();
    await screen.findByText('Fattura');
    down = true;
    await pass(POLL);
    expect(screen.queryByRole('alert')).toBeNull();
    expect(dotted()).toEqual(['Offerta quadri']);
  });

  it('says its word in Italian', async () => {
    await i18n.changeLanguage('it');
    unread = new Set(['c-1']);
    mount();
    expect(await screen.findByText('Novità')).toBeTruthy();
  });
});

// Measured live on 2026-12-27: after an answer written again, the page that asked for it kept the old
// order until it was reloaded.
it('moves a chat to the top after its answer, the one on screen too', async () => {
  mount('c-2');
  await screen.findByText('Fattura');
  const order = () => screen.getAllByText(/^(Offerta quadri|Fattura)$/).map((el) => el.textContent);
  expect(order()).toEqual(['Offerta quadri', 'Fattura']);
  secondary = [...secondary].reverse();
  await pass(POLL);
  expect(order()).toEqual(['Fattura', 'Offerta quadri']);
});

describe('any chat with a dot', () => {
  it('counts the others, not the one on screen', async () => {
    unread = new Set(['c-1']);
    const { wrapper } = mount();
    const { result, rerender } = renderHook(({ id }) => useAnyUnread(id), {
      wrapper,
      initialProps: { id: '' },
    });
    await screen.findByText('Fattura');
    expect(result.current).toBe(true);
    rerender({ id: 'c-1' });
    expect(result.current).toBe(false);
    unread = new Set(['c-1', 'main-1']);
    await pass(POLL);
    expect(result.current).toBe(true);
  });
});
