import type { ReactNode } from 'react';
import { createBrowserRouter, MemoryRouter, useBlocker } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query';
import { act, fireEvent, render, renderHook, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { closePushBrowser, openPushBrowser, PUSH_KEY_BYTES } from '../test/pushBrowser';
import { readUnsent, writeUnsent } from '../chat/unsentText';
import { useLogoutSession } from './useLogoutSession';

let client = new QueryClient();

function wrapper({ children }: { readonly children: ReactNode }) {
  return (
    <QueryClientProvider client={client}>
      <MemoryRouter>{children}</MemoryRouter>
    </QueryClientProvider>
  );
}

/** The server: an Authula sign-out, and the removal answered with `remove`. */
function serve(remove: () => Promise<Response>, signOutStatus = 200) {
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
      if (url.startsWith('/api/push/')) return remove();
      return Promise.resolve(Response.json({}, { status: signOutStatus }));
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
      'DELETE /api/push/devices/d-1',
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

  it('ends the session when the removal fails', async () => {
    const calls = serve(() => Promise.reject(new TypeError('offline')));
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    await signOut();
    expect(calls.at(-1)).toBe('POST /auth/sign-out');
  });
});
