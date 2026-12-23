import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, MemoryRouter, Route, RouterProvider, Routes } from 'react-router';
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

  it('loads the mail client page in place of the login page', async () => {
    const replace = vi.fn();
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: {
        origin: originalLocation.origin,
        href: `${originalLocation.origin}/login?next=%2FMailClient%2Femail%2F42`,
        pathname: '/login',
        search: '?next=%2FMailClient%2Femail%2F42',
        replace,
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
      expect(replace.mock.calls).toEqual([['/MailClient/email/42']]);
    });
  });
});

describe('LoginPage submit before the auth config has answered', () => {
  it('waits for the CSRF token the config carries, then signs in', async () => {
    let answerConfig = (_res: Response): void => undefined;
    const fetchMock = vi
      .fn()
      .mockImplementationOnce(
        () =>
          new Promise<Response>((resolve) => {
            answerConfig = resolve;
          }),
      )
      .mockResolvedValueOnce(new Response('{"session":{"id":"s1"}}', { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);
    renderWithCachedAdmin();

    await submitCredentials();
    await screen.findByRole('button', { name: 'Signing in...' });
    expect(fetchMock).toHaveBeenCalledTimes(1);
    answerConfig(authulaConfig());

    await screen.findByText('cockpit home');
    const [url, init] = fetchMock.mock.calls[1] as unknown as [string, RequestInit];
    expect(url).toBe('/auth/email-password/sign-in');
    expect(init.headers).toMatchObject({ 'X-AUTHULA-CSRF-TOKEN': 'csrf-token' });
    expect(init.body).toBe('{"email":"member@example.com","password":"correct-horse"}');
  });
});

// Aura restarting while the page loads: the page must not need a reload once Aura is back.
describe('LoginPage after a failed auth config read', () => {
  const failedRead = () => Promise.resolve(new Response('starting', { status: 503 }));

  it('reads it again on submit, and the code step has its token too', async () => {
    const fetchMock = vi
      .fn()
      .mockImplementationOnce(failedRead)
      .mockResolvedValueOnce(authulaConfig())
      .mockResolvedValueOnce(new Response('{"totp_redirect":true}', { status: 200 }))
      .mockResolvedValueOnce(new Response('{"session":{"id":"s1"}}', { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);
    renderWithCachedAdmin();

    await submitCredentials();
    fireEvent.change(await screen.findByLabelText('Verification code'), {
      target: { value: '123456' },
    });
    fireEvent.submit(screen.getByRole('form', { name: 'Sign in' }));

    await screen.findByText('cockpit home');
    expect(fetchMock.mock.calls.map(([url]) => url as string)).toEqual([
      '/api/auth/config',
      '/api/auth/config',
      '/auth/email-password/sign-in',
      '/auth/totp/verify',
    ]);
  });

  it('says the server is unreachable while the read fails, and tries again next time', async () => {
    const fetchMock = vi
      .fn()
      .mockImplementationOnce(failedRead)
      .mockImplementationOnce(failedRead)
      .mockResolvedValueOnce(authulaConfig())
      .mockResolvedValueOnce(new Response('{"session":{"id":"s1"}}', { status: 200 }));
    vi.stubGlobal('fetch', fetchMock);
    renderWithCachedAdmin();

    await submitCredentials();
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toBe(i18n.t('login.errors.network'));
    expect(fetchMock).toHaveBeenCalledTimes(2);

    await submitCredentials();
    await screen.findByText('cockpit home');
    expect(fetchMock).toHaveBeenCalledTimes(4);
  });
});

describe('LoginPage in the history', () => {
  it('is not where Back leads after a sign-in', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValueOnce(authulaConfig())
        .mockResolvedValueOnce(new Response('{"session":{"id":"s1"}}', { status: 200 })),
    );
    const router = createMemoryRouter(
      [
        { path: '/before', element: <div>page before</div> },
        { path: '/login', element: <LoginPage /> },
        { path: '/', element: <div>cockpit home</div> },
      ],
      { initialEntries: ['/before', '/login'], initialIndex: 1 },
    );
    render(
      <QueryClientProvider client={new QueryClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>,
    );

    await submitCredentials();
    await screen.findByText('cockpit home');
    await act(() => router.navigate(-1));

    expect(router.state.location.pathname).toBe('/before');
    expect(screen.queryByRole('form', { name: 'Sign in' })).toBeNull();
  });
});

// The token's cookie lives 24 hours and a sign-out in another tab drops it: a page left open
// holds a dead one, and Authula refuses it with 403 before it looks at what was sent.
describe('LoginPage with a CSRF token that has died', () => {
  const SIGN_IN = 'POST /auth/email-password/sign-in';
  const CONFIG = 'GET /api/auth/config';

  /** Each config read hands out the next token; each POST gets the next answer, then the last. */
  function serve(...answers: (() => Response)[]) {
    const calls: string[] = [];
    let reads = 0;
    let posts = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        const line = `${init?.method ?? 'GET'} ${url}`;
        if (url === '/api/auth/config') {
          calls.push(line);
          reads += 1;
          return Promise.resolve(
            Response.json({ provider: 'authula', csrf_token: `token-${String(reads)}` }),
          );
        }
        const token = new Headers(init?.headers).get('X-AUTHULA-CSRF-TOKEN') ?? '';
        calls.push(`${line} ${token}`);
        const answer = answers[Math.min(posts, answers.length - 1)];
        posts += 1;
        return Promise.resolve(answer?.());
      }),
    );
    return calls;
  }

  const refused = () => new Response('{}', { status: 403 });
  const accepted = () => new Response('{"session":{"id":"s1"}}', { status: 200 });

  it('signs in on the same press with a new token', async () => {
    const calls = serve(refused, accepted);
    renderWithCachedAdmin();

    await submitCredentials();

    await screen.findByText('cockpit home');
    expect(calls).toEqual([CONFIG, `${SIGN_IN} token-1`, CONFIG, `${SIGN_IN} token-2`]);
  });

  it('tries once more and no further against a server that keeps refusing', async () => {
    const calls = serve(refused);
    renderWithCachedAdmin();

    await submitCredentials();

    expect((await screen.findByRole('alert')).textContent).toBe(i18n.t('login.errors.unavailable'));
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    expect(calls).toEqual([CONFIG, `${SIGN_IN} token-1`, CONFIG, `${SIGN_IN} token-2`]);
  });

  it('reads nothing again after a wrong password', async () => {
    const calls = serve(() => new Response('{}', { status: 401 }));
    renderWithCachedAdmin();

    await submitCredentials();

    await screen.findByRole('alert');
    expect(calls).toEqual([CONFIG, `${SIGN_IN} token-1`]);
  });

  it('gives the two-factor code a new token too', async () => {
    const calls = serve(
      () => new Response('{"totp_redirect":true}', { status: 200 }),
      refused,
      accepted,
    );
    renderWithCachedAdmin();

    await submitCredentials();
    fireEvent.change(await screen.findByLabelText('Verification code'), {
      target: { value: '123456' },
    });
    fireEvent.submit(screen.getByRole('form', { name: 'Sign in' }));

    await screen.findByText('cockpit home');
    expect(calls).toEqual([
      CONFIG,
      `${SIGN_IN} token-1`,
      'POST /auth/totp/verify token-1',
      CONFIG,
      'POST /auth/totp/verify token-2',
    ]);
  });
});
