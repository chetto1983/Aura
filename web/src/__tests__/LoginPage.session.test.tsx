import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter, Route, Routes } from 'react-router';
import { expectSessionEnd, installSessionExpiryRedirect } from '../api/sessionExpiry';
import i18n from '../i18n/i18n';
import { LoginPage } from '../routes/LoginPage';

// Sign-out stays inside this SPA, so the query cache outlives the session that filled it: a
// previous admin's `me` (fresh for 60 s) would make the next identity's cockpit render admin
// surfaces. Signing in must start from an empty cache.

const PREVIOUS_ADMIN = { identity_id: 'admin', capabilities: ['identity.create'] };

function authulaConfig() {
  return new Response(
    JSON.stringify({
      provider: 'authula',
      auth_base_path: '/auth',
      csrf_header_name: 'X-AUTHULA-CSRF-TOKEN',
      csrf_token: 'csrf-token',
    }),
    { status: 200, headers: { 'Content-Type': 'application/json' } },
  );
}

function renderWithCachedAdmin(entry = '/login') {
  const client = new QueryClient();
  client.setQueryData(['me'], PREVIOUS_ADMIN);
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[entry]}>
        <Routes>
          <Route path="/login" element={<LoginPage />} />
          <Route path="/" element={<div>cockpit home</div>} />
          <Route path="/c/:id" element={<div>conversation page</div>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return client;
}

async function submitCredentials() {
  fireEvent.change(await screen.findByLabelText('Operator email'), {
    target: { value: 'member@example.com' },
  });
  fireEvent.change(screen.getByLabelText('Password'), { target: { value: 'correct-horse' } });
  fireEvent.submit(screen.getByRole('form', { name: 'Sign in' }));
}

afterEach(async () => {
  await i18n.changeLanguage('en');
  vi.unstubAllGlobals();
});

describe('LoginPage session boundary', () => {
  it('drops the previous identity cache on a password sign-in', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(authulaConfig())
        .mockResolvedValueOnce(new Response('{"session":{"id":"s1"}}', { status: 200 })),
    );
    const client = renderWithCachedAdmin();

    await submitCredentials();

    await screen.findByText('cockpit home');
    expect(client.getQueryData(['me'])).toBeUndefined();
  });

  it('drops the previous identity cache on a TOTP sign-in', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(authulaConfig())
        .mockResolvedValueOnce(new Response('{"totp_redirect":true}', { status: 200 }))
        .mockResolvedValueOnce(new Response('{"session":{"id":"s1"}}', { status: 200 })),
    );
    const client = renderWithCachedAdmin();

    await submitCredentials();
    fireEvent.change(await screen.findByLabelText('Verification code'), {
      target: { value: '123456' },
    });
    fireEvent.submit(screen.getByRole('form', { name: 'Sign in' }));

    await screen.findByText('cockpit home');
    expect(client.getQueryData(['me'])).toBeUndefined();
  });
});

// A 401 sends the person to /login?expired=1&next=<where they were> (api/sessionExpiry.ts);
// signing in again must land them back there, and only ever on this origin.
describe('LoginPage return after an expired session', () => {
  it('returns to the conversation after a password sign-in', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(authulaConfig())
        .mockResolvedValueOnce(new Response('{"session":{"id":"s1"}}', { status: 200 })),
    );
    renderWithCachedAdmin('/login?expired=1&next=%2Fc%2Fthread-1');

    await submitCredentials();

    await screen.findByText('conversation page');
  });

  it('returns to the conversation after a TOTP sign-in', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(authulaConfig())
        .mockResolvedValueOnce(new Response('{"totp_redirect":true}', { status: 200 }))
        .mockResolvedValueOnce(new Response('{"session":{"id":"s1"}}', { status: 200 })),
    );
    renderWithCachedAdmin('/login?expired=1&next=%2Fc%2Fthread-1');

    await submitCredentials();
    fireEvent.change(await screen.findByLabelText('Verification code'), {
      target: { value: '123456' },
    });
    fireEvent.submit(screen.getByRole('form', { name: 'Sign in' }));

    await screen.findByText('conversation page');
  });

  it('ignores a next that leaves this origin', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(authulaConfig())
        .mockResolvedValueOnce(new Response('{"session":{"id":"s1"}}', { status: 200 })),
    );
    renderWithCachedAdmin('/login?expired=1&next=%2F%2Fevil.example%2F');

    await submitCredentials();

    await screen.findByText('cockpit home');
  });
});

// A password change ends every session on purpose (auth/passwordChangeApi.ts), so the page says
// so instead of calling it an expiry, even when a request that met the ended session added it.
describe('LoginPage after a password change', () => {
  it.each([
    ['/login?password_changed=1', 'en', 'Password changed: sign in with the new one'],
    ['/login?password_changed=1&expired=1', 'en', 'Password changed: sign in with the new one'],
    ['/login?password_changed=1', 'it', 'Password cambiata: accedi con quella nuova'],
  ])('%s in %s says the password changed', async (entry, language, notice) => {
    await i18n.changeLanguage(language);
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(authulaConfig()));
    renderWithCachedAdmin(entry);

    expect(screen.getByRole('status').textContent).toBe(notice);
    expect(screen.queryByText(i18n.t('login.sessionExpired'))).toBeNull();
    await screen.findByLabelText(i18n.t('login.authula.emailLabel'));
  });
});

// Signing out during the change's notice keeps the person in this page (a router navigation),
// so the reason the change set would otherwise outlive it: a real expiry of the NEXT session,
// hours later, must still say "expired".
describe('LoginPage after a sign-out during the password-change notice', () => {
  const originalLocation = window.location;

  afterEach(() => {
    expectSessionEnd('password_changed')();
    Object.defineProperty(window, 'location', { configurable: true, value: originalLocation });
  });

  it('forgets the password change once a new session starts in this page', async () => {
    const assign = vi.fn();
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: {
        origin: originalLocation.origin,
        href: `${originalLocation.origin}/c/thread-1`,
        pathname: '/c/thread-1',
        search: '',
        assign,
      },
    });
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(authulaConfig())
        .mockResolvedValueOnce(new Response('{"session":{"id":"s1"}}', { status: 200 }))
        .mockResolvedValueOnce(
          new Response(null, { status: 401, headers: { 'WWW-Authenticate': 'Session' } }),
        ),
    );
    installSessionExpiryRedirect();
    expectSessionEnd('password_changed');
    renderWithCachedAdmin();

    await submitCredentials();
    await screen.findByText('cockpit home');
    await window.fetch('/api/conversations');

    expect(assign.mock.calls).toEqual([['/login?expired=1&next=%2Fc%2Fthread-1']]);
  });
});

// The mail client is Gofer's own pages behind Caddy, not a route of this SPA: a sign-in that
// Caddy's forward_auth sent here returns to it with a full page load.
describe('LoginPage return to the mail client', () => {
  const originalLocation = window.location;

  afterEach(() => {
    Object.defineProperty(window, 'location', { configurable: true, value: originalLocation });
  });

  it('loads the mail client page after a password sign-in', async () => {
    const assign = vi.fn();
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: {
        origin: originalLocation.origin,
        href: `${originalLocation.origin}/login?next=%2FMailClient%2Femail%2F42`,
        pathname: '/login',
        search: '?next=%2FMailClient%2Femail%2F42',
        assign,
      },
    });
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(authulaConfig())
        .mockResolvedValueOnce(new Response('{"session":{"id":"s1"}}', { status: 200 })),
    );
    renderWithCachedAdmin('/login?next=%2FMailClient%2Femail%2F42');

    await submitCredentials();

    await vi.waitFor(() => {
      expect(assign.mock.calls).toEqual([['/MailClient/email/42']]);
    });
  });
});
