import { StrictMode } from 'react';
import { act, configure, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import '../i18n/i18n';
import { AppShell } from '../AppShell';
import { readUnsent } from '../chat/unsentText';
import { MAIN_CHAT } from '@/test/mainChat';

// Operator, 2026-12-24: after Documenti, Chat came back as a new chat; and a tapped mail
// notification that loads Aura again took away the conversation and the text not sent yet.

const me = vi.hoisted(() => ({ identityId: 'ada' }));
const created: { current: () => Promise<Response> } = {
  current: () => Promise.reject(new Error()),
};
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
  // Each step mounts a page of the whole cockpit, which takes over a second on a loaded CI runner.
  beforeAll(() => {
    configure({ asyncUtilTimeout: 10_000 });
  });
  afterAll(() => {
    configure({ asyncUtilTimeout: 1000 });
  });
  beforeEach(() => {
    localStorage.clear();
    me.identityId = 'ada';
    created.current = () =>
      Promise.resolve(
        new Response(JSON.stringify({ ID: 'made', Status: 'active' }), { status: 201 }),
      );
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : String(input);
        if (url.endsWith('/api/conversations') && init?.method === 'POST') return created.current();
        const body = url.includes('/api/conversations') ? JSON.stringify([MAIN_CHAT]) : '{}';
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

  it('is the chat left open, the empty page included, and the main one for another', async () => {
    cockpit('/c/one').close();
    me.identityId = 'bruno';
    const other = cockpit('/mail/');
    await waitFor(() => {
      expect(other.router.state.location.pathname).toBe('/');
    });
    other.close();

    me.identityId = 'ada';
    cockpit('/new').close();
    const empty = cockpit('/mail/');
    await waitFor(() => {
      expect(empty.router.state.location.pathname).toBe('/new');
    });
    empty.close();

    cockpit('/').close();
    const { router } = cockpit('/mail/');
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/');
    });
  });

  it('keeps the text of the empty page under "New chat", and makes no chat for it', async () => {
    const { router } = cockpit('/new');
    await type('half a message');
    await act(() => router.navigate('/c/one'));
    expect((await field()).value).toBe('');
    const [start] = screen.getAllByRole('button', { name: 'New chat' });
    if (start === undefined) throw new Error('no way to a new chat');
    fireEvent.click(start);
    await waitFor(() => {
      expect(router.state.location.pathname).toBe('/new');
    });
    expect((await field()).value).toBe('half a message');
    expect(fetch).not.toHaveBeenCalledWith(
      '/api/conversations',
      expect.objectContaining({ method: 'POST' }),
    );
  }, 20_000);

  it.each([
    ['and not come back to yet', false],
    ['and come back to at once', true],
  ])(
    'gives back a first message whose page was left before its conversation was made, %s',
    async (_, back) => {
      let answer: (made: Response) => void = () => {
        throw new Error('nothing was asked for');
      };
      created.current = () =>
        new Promise((resolve) => {
          answer = resolve;
        });
      const { router } = cockpit('/new');
      await type('the first message');
      fireEvent.click(screen.getByRole('button', { name: 'Send message' }));
      await type('and a second');
      await go('Studio');
      if (back) {
        await go('Chat');
        expect((await field()).value).toBe('and a second');
      }
      act(() => {
        answer(new Response(JSON.stringify({ ID: 'made', Status: 'active' }), { status: 201 }));
      });
      // The page that would have run it is gone, so the run is not taken: the empty page has it.
      await waitFor(() => {
        expect(router.state.location.pathname).toBe('/new');
      });
      if (!back) await go('Chat');
      await waitFor(async () => {
        expect((await field()).value).toBe('the first message\n\nand a second');
      });
    },
    20_000,
  );

  it('gives back a first message whose conversation cannot be made', async () => {
    created.current = () => Promise.reject(new TypeError('offline'));
    cockpit('/new');
    await type('the first message');
    fireEvent.click(screen.getByRole('button', { name: 'Send message' }));
    await waitFor(async () => {
      expect((await field()).value).toBe('the first message');
    });
    expect(readUnsent('new.ada')).toBe('the first message');
  }, 20_000);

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
