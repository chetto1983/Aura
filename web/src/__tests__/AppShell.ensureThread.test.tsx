import { afterEach, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { AppShell } from '../AppShell';
import { MAIN_CHAT } from '../test/mainChat';

// A send with a file waits for the upload, so a second one can leave before the first has its
// chat. Both get the same one.
const asked: Promise<string>[] = [];

vi.mock('../chat/ExternalStoreChat', () => ({
  ExternalStoreChat: ({
    onEnsureThread,
  }: {
    readonly onEnsureThread: (text: string, effort: string) => Promise<string>;
  }) => (
    <button
      onClick={() => {
        asked.push(onEnsureThread('one', 'auto'), onEnsureThread('two', 'auto'));
      }}
    >
      send twice
    </button>
  ),
}));
vi.mock('../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: false, identityId: 'ada' }),
}));
vi.mock('../onboarding/onboardingApi', () => ({
  fetchOnboardingStatus: () => Promise.resolve({ required: false }),
}));

afterEach(() => {
  vi.unstubAllGlobals();
  localStorage.clear();
});

it('makes one chat for two sends of the empty page', async () => {
  let posts = 0;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : String(input);
      if (url === '/api/conversations' && init?.method === 'POST') {
        posts += 1;
        return Promise.resolve(
          new Response(JSON.stringify({ ID: `made-${String(posts)}` }), { status: 201 }),
        );
      }
      const body = url.startsWith('/api/conversations') ? [MAIN_CHAT] : {};
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
    }),
  );
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <RouterProvider
        router={createMemoryRouter([{ path: '/*', element: <AppShell /> }], {
          initialEntries: ['/new'],
        })}
      />
    </QueryClientProvider>,
  );
  fireEvent.click(await screen.findByRole('button', { name: 'send twice' }, { timeout: 15_000 }));
  await waitFor(() => {
    expect(asked).toHaveLength(2);
  });
  expect(await Promise.all(asked)).toEqual(['made-1', 'made-1']);
  expect(posts).toBe(1);
}, 30_000);
