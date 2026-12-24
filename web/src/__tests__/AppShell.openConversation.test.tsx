import { StrictMode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../i18n/i18n';
import { AppShell } from '../AppShell';

// Operator, 2026-12-24: after Documenti, Chat came back as a new chat; and a tapped mail
// notification that loads Aura again took away the conversation and the text not sent yet.

const me = vi.hoisted(() => ({ identityId: 'ada' }));
vi.mock('../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: false, identityId: me.identityId }),
}));
vi.mock('../onboarding/onboardingApi', () => ({
  fetchOnboardingStatus: () => Promise.resolve({ required: false }),
}));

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
    <StrictMode>
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </StrictMode>,
  );
  return { router, close: view.unmount };
}

const surface = () => document.querySelector<HTMLElement>('.aura-shell')?.dataset.surface;
const go = async (page: string) => {
  fireEvent.click(await screen.findByRole('button', { name: page }));
};
// The first of them waits for the chat's own chunk.
const field = () =>
  screen.findByRole<HTMLTextAreaElement>('textbox', { name: 'Ask Aura' }, { timeout: 15_000 });
const type = async (text: string) => {
  fireEvent.change(await field(), { target: { value: text } });
};

describe('AppShell — the open conversation', () => {
  beforeEach(() => {
    localStorage.clear();
    me.identityId = 'ada';
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : String(input);
        const body = url.includes('/api/conversations') ? '[]' : '{}';
        return Promise.resolve(new Response(body, { status: 200 }));
      }),
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it.each([[['Documents']], [['Documents', 'Studio']]])(
    'comes back from %j, with the text not sent',
    async (pages) => {
      const { router } = cockpit('/c/one');
      await type('not sent');
      for (const page of pages) await go(page);
      expect(surface()).toBe(pages.at(-1)?.toLowerCase());
      await go('Chat');
      expect(router.state.location.pathname).toBe('/c/one');
      expect((await field()).value).toBe('not sent');
    },
    20_000,
  );

  it('is there behind a mail page that loads Aura again, with the text not sent', async () => {
    const before = cockpit('/c/one');
    await type('not sent');
    before.close();

    const { router } = cockpit('/mail/folder/f1');
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/c/one');
    });
    expect(surface()).toBe('posta');
    await go('Chat');
    expect((await field()).value).toBe('not sent');
  }, 20_000);

  it('is there behind Documenti opened on its own address', async () => {
    cockpit('/c/one').close();
    const { router } = cockpit('/documents');
    await go('Chat');
    expect(router.state.location.pathname).toBe('/c/one');
  }, 20_000);

  it('is a new chat once a new chat was opened, and for another identity', async () => {
    cockpit('/c/one').close();
    me.identityId = 'bruno';
    const other = cockpit('/mail/');
    await waitFor(() => {
      expect(other.router.state.location.pathname).toBe('/');
    });
    other.close();

    me.identityId = 'ada';
    cockpit('/').close();
    const { router } = cockpit('/mail/');
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/');
    });
  });

  it('gives way to the conversation a link names', async () => {
    const { router } = cockpit('/c/one');
    await type('for one');
    await act(() => router.navigate('/c/two'));
    expect((await field()).value).toBe('');
    await act(() => router.navigate('/documents'));
    await go('Chat');
    expect(router.state.location.pathname).toBe('/c/two');
  }, 20_000);
});
