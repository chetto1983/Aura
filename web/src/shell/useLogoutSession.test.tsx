import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';
import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { closePushBrowser, openPushBrowser, PUSH_KEY_BYTES } from '../test/pushBrowser';
import { useLogoutSession } from './useLogoutSession';

function wrapper({ children }: { readonly children: ReactNode }) {
  return <MemoryRouter>{children}</MemoryRouter>;
}

/** The server: an Authula sign-out, and the removal answered with `remove`. */
function serve(remove: () => Promise<Response>) {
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
      return url.startsWith('/api/push/') ? remove() : Promise.resolve(Response.json({}));
    }),
  );
  return calls;
}

async function signOut() {
  const { result } = renderHook(() => useLogoutSession(), { wrapper });
  await act(() => result.current.logout());
}

beforeEach(() => {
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

  it('ends the session when the removal fails', async () => {
    const calls = serve(() => Promise.reject(new TypeError('offline')));
    openPushBrowser({ permission: 'granted', subscribed: PUSH_KEY_BYTES });
    await signOut();
    expect(calls.at(-1)).toBe('POST /auth/sign-out');
  });
});
