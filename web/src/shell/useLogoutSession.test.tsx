import type { ReactNode } from 'react';
import { createBrowserRouter, MemoryRouter, useBlocker } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import { act, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { closePushBrowser, openPushBrowser, PUSH_KEY, PUSH_KEY_BYTES } from '../test/pushBrowser';
import { keepPushSaved } from '../settings/notifications/pushDevice';
import { readUnsent, writeUnsent } from '../chat/unsentText';
import { useInUse } from './useInUse';
import { useLogoutSession } from './useLogoutSession';

let client = new QueryClient();

function wrapper({ children }: { readonly children: ReactNode }) {
  return (
    <QueryClientProvider client={client}>
      <MemoryRouter>{children}</MemoryRouter>
    </QueryClientProvider>
  );
}

/** The server: an Authula sign-out, which ends the session once `ending` has run, and the removal
 * answered with `remove`. */
function serve(
  remove: () => Promise<Response>,
  signOutStatus = 200,
  ending: () => Promise<unknown> = () => Promise.resolve(),
) {
  const calls: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${url}`);
      if (url === '/api/auth/config') {
        return Promise.resolve(
          Response.json({ provider: 'authula', auth_base_path: '/auth', csrf_token: 't' }),
        );
      }
      if (url === '/api/me') return Promise.resolve(Response.json({ identity_id: 'ada' }));
      if (url === '/api/push/key') return Promise.resolve(Response.json({ publicKey: PUSH_KEY }));
      if (url.startsWith('/api/push/')) return remove();
      return ending().then(() => Response.json({}, { status: signOutStatus }));
    }),
  );
  return calls;
}

async function signOut() {
  const { result } = renderHook(() => useLogoutSession(), { wrapper });
  await act(() => result.current.logout());
}

beforeEach(() => {
  window.history.replaceState(null, '', '/');
  client = new QueryClient();
  localStorage.clear();
  localStorage.setItem('aura.push.device', 'd-1');
});

afterEach(() => {
  closePushBrowser();
});

describe('useLogoutSession', () => {
  it('removes this device first, then ends the session', async () => {
    const calls = serve(() => Promise.resolve(new Response(null, { status: 204 })));
    const browser = openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    await signOut();
    expect(calls).toEqual([
      'DELETE /api/push/devices/d-1?leaving=1',
      'GET /api/auth/config',
      'POST /auth/sign-out',
    ]);
    expect(browser.held()).toBeNull();
  });

  it('forgets what was read of this device when the sign-out is refused', async () => {
    serve(() => Promise.resolve(new Response(null, { status: 204 })), 403);
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    client.setQueryData(['settings', 'push'], 'on');
    await signOut();
    expect(client.getQueryData(['settings', 'push'])).toBeUndefined();
  });

  // Until the server ends the session it still takes a save: whatever one leaves goes as well.
  describe('with a start of the cockpit still on its way', () => {
    const saved = () => Promise.resolve(new Response(null, { status: 204 }));
    beforeEach(() => {
      vi.useFakeTimers();
      localStorage.setItem('aura.push.on.ada', '1');
    });
    afterEach(() => {
      vi.useRealTimers();
    });

    async function signOutInTime() {
      const { result } = renderHook(() => useLogoutSession(), { wrapper });
      await act(async () => {
        const leaving = result.current.logout();
        await vi.advanceTimersByTimeAsync(5000);
        await leaving;
      });
    }

    it('drops a subscription the browser finished after the first drop', async () => {
      const browser = openPushBrowser({ permission: 'granted' });
      const subscribe = browser.subscribe.getMockImplementation();
      let finish = (): void => undefined;
      const slow = new Promise<void>((resolve) => {
        finish = resolve;
      });
      browser.subscribe.mockImplementation(async () => {
        await slow;
        if (subscribe === undefined) throw new Error('no browser');
        return subscribe();
      });
      let starting = Promise.resolve();
      const heldAtTheEnd: boolean[] = [];
      const calls = serve(saved, 200, async () => {
        finish();
        await starting;
        heldAtTheEnd.push(browser.held() !== null);
      });
      starting = keepPushSaved();
      await vi.advanceTimersByTimeAsync(100);
      await signOutInTime();
      expect(calls).toContain('PUT /api/push/devices/d-1?renew=1');
      expect(heldAtTheEnd).toEqual([true]);
      expect(browser.held()).toBeNull();
    });

    it('drops the subscription of a tab that started meanwhile', async () => {
      const browser = openPushBrowser({ permission: 'granted' });
      vi.resetModules();
      const otherTab = await import('../settings/notifications/pushDevice');
      const read: string[] = [];
      serve(saved, 200, async () => {
        read.push(await otherTab.readPushSupport());
      });
      await signOutInTime();
      expect(read).toEqual(['on']);
      expect(browser.held()).toBeNull();
    });
  });

  it('turns this device on again when the sign-out is refused', async () => {
    const calls = serve(() => Promise.resolve(new Response(null, { status: 204 })), 403);
    const browser = openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    await keepPushSaved();
    await signOut();
    await vi.waitFor(() => {
      expect(calls.at(-1)).toBe('PUT /api/push/devices/d-1?renew=1');
    });
    expect(browser.held()).not.toBeNull();
  });

  it('empties the cache only once the signed-in page is gone, and asks for nothing more', async () => {
    serve(() => Promise.resolve(new Response(null, { status: 204 })));
    const read = vi.fn(() => Promise.resolve('the operator'));
    function SignedIn() {
      const { data } = useQuery({ queryKey: ['me'], queryFn: read });
      const { logout } = useLogoutSession();
      return <button onClick={() => void logout()}>{data}</button>;
    }
    const router = createBrowserRouter([
      { path: '/', element: <SignedIn /> },
      { path: '/login', element: <p>the sign-in page</p> },
    ]);
    const clear = client.clear.bind(client);
    const clearedUnder: string[] = [];
    vi.spyOn(client, 'clear').mockImplementation(() => {
      clearedUnder.push(screen.queryByRole('button') === null ? 'sign-in' : 'signed in');
      clear();
    });
    render(
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );

    writeUnsent('c-1', 'not sent');
    fireEvent.click(await screen.findByRole('button', { name: 'the operator' }));

    await screen.findByText('the sign-in page');
    await vi.waitFor(() => {
      expect(clearedUnder).toEqual(['sign-in']);
    });
    expect(readUnsent('c-1')).toBe('');
    expect(client.getQueryCache().getAll()).toEqual([]);
    expect(read).toHaveBeenCalledOnce();
  });

  it('keeps what is on screen when unsaved work holds the page back', async () => {
    serve(() => Promise.resolve(new Response(null, { status: 204 })));
    function Editing() {
      const { data } = useQuery({ queryKey: ['me'], queryFn: () => Promise.resolve('ada') });
      const blocker = useBlocker(true);
      const { logout, logoutPending } = useLogoutSession();
      return (
        <button disabled={logoutPending} onClick={() => void logout()}>
          {data} {blocker.state}
        </button>
      );
    }
    const router = createBrowserRouter([
      { path: '/', element: <Editing /> },
      { path: '/login', element: <p>the sign-in page</p> },
    ]);
    render(
      <QueryClientProvider client={client}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );

    fireEvent.click(await screen.findByRole('button', { name: 'ada unblocked' }));

    // Held back, and able to ask again for the sign-in page once the work is saved.
    const held = await screen.findByRole<HTMLButtonElement>('button', { name: 'ada blocked' });
    await vi.waitFor(() => {
      expect(held.disabled).toBe(false);
    });
    expect(client.getQueryData(['me'])).toBe('ada');
  });

  it('keeps what it has read when the sign-out is refused', async () => {
    serve(() => Promise.resolve(new Response(null, { status: 204 })), 403);
    client.setQueryData(['me'], 'the operator');
    writeUnsent('c-1', 'not sent');
    await signOut();
    expect(client.getQueryData(['me'])).toBe('the operator');
    expect(readUnsent('c-1')).toBe('not sent');
    writeUnsent('c-1', '');
  });

  describe('on a page that told the server it is in use', () => {
    beforeEach(() => {
      vi.spyOn(document, 'hasFocus').mockReturnValue(true);
    });
    afterEach(() => {
      vi.restoreAllMocks();
    });

    const touch = () => {
      document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }));
    };

    async function touchThenSignOut() {
      const { result } = renderHook(
        () => {
          useInUse();
          return useLogoutSession();
        },
        { wrapper },
      );
      touch();
      await act(() => result.current.logout());
    }

    const done = () => Promise.resolve(new Response(null, { status: 204 }));

    it('says it is not, while the session still holds', async () => {
      const calls = serve(done);
      await touchThenSignOut();
      expect(calls.indexOf('DELETE /api/push/in-use')).toBeGreaterThan(-1);
      expect(calls.indexOf('DELETE /api/push/in-use')).toBeLessThan(
        calls.indexOf('POST /auth/sign-out'),
      );
    });

    it('does not wait for the answer', async () => {
      const calls = serve(done);
      const answered = vi.mocked(fetch).getMockImplementation();
      vi.mocked(fetch).mockImplementation((url, init) => {
        const answer = answered?.(url, init) ?? done();
        return url === '/api/push/in-use' && init?.method === 'DELETE'
          ? new Promise<Response>(() => undefined)
          : answer;
      });
      await touchThenSignOut();
      expect(calls.at(-1)).toBe('POST /auth/sign-out');
    });

    it('counts the next touch when the sign-out is refused', async () => {
      const calls = serve(done, 403);
      await touchThenSignOut();
      touch();
      expect(calls.at(-1)).toBe('POST /api/push/in-use');
    });
  });

  it('ends the session when the removal fails', async () => {
    const calls = serve(() => Promise.reject(new TypeError('offline')));
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    await signOut();
    expect(calls.at(-1)).toBe('POST /auth/sign-out');
  });
});
