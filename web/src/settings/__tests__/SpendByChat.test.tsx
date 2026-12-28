import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { SpendByChat } from '../SpendByChat';

const json = (value: unknown) =>
  new Response(JSON.stringify(value), { headers: { 'Content-Type': 'application/json' } });

const chat = (ID: string, more: Record<string, unknown> = {}) => ({
  ID,
  Title: ID,
  TitleSet: true,
  Status: 'active',
  CreatedAt: '2026-12-27T09:00:00Z',
  TotalInputTokens: 10_000,
  TotalOutputTokens: 2_000,
  TotalCachedTokens: 5_800,
  TotalCostUSD: 0.25,
  ...more,
});

function serve(list: readonly unknown[], fill: Record<string, number> = {}) {
  const asked = vi.fn((url: string) => {
    if (url === '/api/me')
      return Promise.resolve(json({ identity_id: 'm', capabilities: [], context_window: 100_000 }));
    if (url.startsWith('/api/conversations?') || url === '/api/conversations')
      return Promise.resolve(json(list));
    const id = url.replace('/api/conversations/', '');
    return Promise.resolve(json({ ...chat(id), LastInputTokens: fill[id] ?? 0 }));
  });
  vi.stubGlobal('fetch', asked);
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <SpendByChat />
    </QueryClientProvider>,
  );
  return asked;
}

const row = async (title: string) =>
  within(
    (await screen.findByText(title)).closest<HTMLElement>('[role="listitem"]') ?? document.body,
  );

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('the figures of each chat', () => {
  it('shows tokens, cache, cost and context, the main chat first', async () => {
    const asked = serve([chat('one', { Kind: 'main', Title: 'Aura' }), chat('Holiday')], {
      one: 34_000,
    });
    const main = await row('Main chat');
    expect(await main.findByText('12K tokens · cache 58.0% · context 34.0%')).toBeInTheDocument();
    expect(main.getByText('$0.25')).toBeInTheDocument();
    const rows = screen.getAllByRole('listitem');
    expect(rows[0]).toHaveTextContent('Main chat');
    expect(rows[1]).toHaveTextContent('Holiday');
    // Their own chats and nothing an administrator alone may read.
    expect(
      asked.mock.calls.map(([url]) => url).filter((url) => url.startsWith('/api/admin')),
    ).toEqual([]);
  });

  it('says that a chat has no price, and that one has only part of it', async () => {
    serve([
      chat('Local', { TotalCostUSD: 0, UnpricedTurns: 3 }),
      chat('Mixed', { UnpricedTurns: 1 }),
      chat('Fresh', {
        TotalInputTokens: 0,
        TotalOutputTokens: 0,
        TotalCachedTokens: 0,
        TotalCostUSD: 0,
      }),
    ]);
    expect((await row('Local')).getByText('no price')).toBeInTheDocument();
    expect((await row('Mixed')).getByText('≥ $0.25')).toBeInTheDocument();
    const fresh = await row('Fresh');
    expect(await fresh.findByText('0 tokens · cache — · context —')).toBeInTheDocument();
  });

  it('asks only for the recent ones', async () => {
    const asked = serve(Array.from({ length: 30 }, (_, i) => chat(`c${String(i)}`)));
    await screen.findByText('c19');
    expect(screen.queryByText('c20')).toBeNull();
    expect(asked.mock.calls.filter(([url]) => url.startsWith('/api/conversations/'))).toHaveLength(
      20,
    );
  });

  it('says there is no chat yet', async () => {
    serve([]);
    expect(await screen.findByText('No chat yet.')).toBeInTheDocument();
  });
});
