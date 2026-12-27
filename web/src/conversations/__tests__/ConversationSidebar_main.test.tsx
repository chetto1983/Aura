import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import { ConversationSidebar } from '../ConversationSidebar';
import type { Conversation } from '../useConversations';

function conv(ID: string, Title: string, Kind: 'chat' | 'main' = 'chat'): Conversation {
  return {
    ID,
    Title,
    TitleSet: true,
    IdentityID: 'op-1',
    Status: 'active',
    Kind,
    Model: 'm',
    TotalInputTokens: 0,
    TotalOutputTokens: 0,
    TotalCachedTokens: 0,
    TotalCostUSD: 0,
    CreatedAt: '2026-06-17T10:00:00Z',
  };
}

const ROWS = [conv('c-recent', 'Latest run'), conv('c-older', 'Older run')];

describe('ConversationSidebar — the main chat', () => {
  const MAIN = conv('c-main', 'Aura', 'main');

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  function renderList(rows: readonly Conversation[]) {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify(rows), { status: 200 }))),
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <ConversationSidebar activeId="" onSelect={() => undefined} onOpenHit={() => undefined} />
      </QueryClientProvider>,
    );
  }

  it('stands first, over the heading of the others, with no menu and no checkbox', async () => {
    renderList([MAIN, ...ROWS]);
    const main = await screen.findByRole('button', { name: 'Aura' });
    const others = screen.getByRole('heading', { name: 'Other chats' });
    expect(main.compareDocumentPosition(others) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0);
    expect(screen.getAllByRole('button', { name: 'Conversation actions' })).toHaveLength(2);
    fireEvent.click(screen.getByRole('button', { name: 'Select conversations' }));
    expect(screen.getAllByRole('checkbox', { name: /run/ })).toHaveLength(2);
    expect(screen.queryByRole('checkbox', { name: /Aura/ })).toBeNull();
    expect(screen.getByRole('button', { name: 'Aura' })).toBeTruthy();
  });

  it('is the same row, with its snippet, for a search hit', async () => {
    const onOpenHit = vi.fn();
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const hits = [{ ConversationID: 'c-main', Seq: 3, Content: 'a meteo note', Similarity: 1 }];
        const body = (input instanceof Request ? input.url : String(input)).includes('/search')
          ? hits
          : [MAIN, ...ROWS];
        return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
      }),
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <ConversationSidebar activeId="" onSelect={() => undefined} onOpenHit={onOpenHit} />
      </QueryClientProvider>,
    );
    fireEvent.change(screen.getByPlaceholderText('Search conversations'), {
      target: { value: 'meteo' },
    });
    await screen.findByText('meteo');
    expect(screen.getAllByRole('button', { name: 'Aura' })).toHaveLength(1);
    expect(screen.queryByRole('button', { name: 'Conversation actions' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Aura' }));
    expect(onOpenHit).toHaveBeenCalledWith('c-main', 3);
  });

  it('leaves nothing to select when it is the only chat', async () => {
    renderList([MAIN]);
    await screen.findByRole('button', { name: 'Aura' });
    expect(screen.queryByRole('button', { name: 'Select conversations' })).toBeNull();
  });
});
