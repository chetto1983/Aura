import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { ChatNearlyFull } from '../ChatNearlyFull';

const json = (value: unknown) =>
  new Response(JSON.stringify(value), { headers: { 'Content-Type': 'application/json' } });

const NEARLY = 'This chat is nearly full';

function show(used: number, events: readonly Record<string, unknown>[] = [], threadId = 'conv-1') {
  const asked = vi.fn((url: string) => {
    if (url === '/api/me')
      return Promise.resolve(json({ identity_id: 'm', capabilities: [], context_window: 1000 }));
    if (url.endsWith('/rot-events')) return Promise.resolve(json(events));
    return Promise.resolve(json({ ID: 'conv-1', LastInputTokens: used }));
  });
  vi.stubGlobal('fetch', asked);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ChatNearlyFull threadId={threadId} />
    </QueryClientProvider>,
  );
  return { asked, client };
}

const read = (client: QueryClient) =>
  waitFor(() => {
    expect(client.isFetching()).toBe(0);
  });

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('the line above the box', () => {
  it('stands from 85% of the window', async () => {
    show(850);
    expect(await screen.findByRole('status')).toHaveTextContent(NEARLY);
  });

  it('is not there below it, nor in a page with no chat', async () => {
    const { client } = show(840);
    await read(client);
    expect(screen.queryByText(NEARLY)).toBeNull();
    vi.unstubAllGlobals();
    const empty = show(999, [], '');
    await read(empty.client);
    expect(screen.queryByText(NEARLY)).toBeNull();
  });

  it('stands when the chat could not be shortened, however full', async () => {
    show(10, [{ TS: '', Action: 'compaction_failed_hard_drop', PairsDropped: 2 }]);
    expect(await screen.findByRole('status')).toHaveTextContent(NEARLY);
  });

  it('is not there for turns dropped as usual', async () => {
    const { client } = show(10, [{ TS: '', Action: 'hard_drop_pairs', PairsDropped: 2 }]);
    await read(client);
    expect(screen.queryByText(NEARLY)).toBeNull();
  });
});
