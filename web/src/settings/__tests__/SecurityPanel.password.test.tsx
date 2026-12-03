import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { expectSessionEnd, installSessionExpiryRedirect } from '../../api/sessionExpiry';
import i18n from '../../i18n/i18n';
import { SecurityPanel } from '../SecurityPanel';

// The Settings mount of the password change: the form itself is PasswordChangeForm's tests.
// These install the app's real session-expiry redirect, because the change ends every session
// and a background request meeting that 401 is what decides where the page goes.

const originalLocation = window.location;

// The auth gate's refusal of an ended session (internal/agui/auth.go).
const SESSION_ENDED = { status: 401, headers: { 'WWW-Authenticate': 'Session' } };

function stubServer(change: ResponseInit, changeBody?: unknown) {
  const sent: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      sent.push(`${(init?.method ?? 'GET').toUpperCase()} ${url}`);
      if (url === '/api/me') {
        const me = { identity_id: 'ada', capabilities: [], totp_enabled: false };
        return Promise.resolve(new Response(JSON.stringify(me), { status: 200 }));
      }
      if (url === '/api/me/password') {
        const body = changeBody === undefined ? null : JSON.stringify(changeBody);
        return Promise.resolve(new Response(body, change));
      }
      if (url === '/api/conversations') {
        return Promise.resolve(new Response(null, SESSION_ENDED));
      }
      return Promise.resolve(new Response(null, { status: 404 }));
    }),
  );
  installSessionExpiryRedirect();
  return sent;
}

function atSettings() {
  const assign = vi.fn();
  Object.defineProperty(window, 'location', {
    configurable: true,
    value: {
      origin: originalLocation.origin,
      href: `${originalLocation.origin}/settings`,
      pathname: '/settings',
      search: '',
      assign,
    },
  });
  return assign;
}

function renderPanel() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <SecurityPanel />
    </QueryClientProvider>,
  );
}

const tr = (key: string) => i18n.t(`settings.security.password.${key}`);

async function submitChange() {
  fireEvent.change(await screen.findByLabelText(tr('currentLabel')), {
    target: { value: 'my-old-Secret1' },
  });
  fireEvent.change(screen.getByLabelText(tr('newLabel')), {
    target: { value: 'my-new-Secret2' },
  });
  fireEvent.change(screen.getByLabelText(tr('confirmLabel')), {
    target: { value: 'my-new-Secret2' },
  });
  fireEvent.submit(screen.getByRole('form', { name: tr('title') }));
}

// A request another part of the page sends once the change has ended the session.
async function backgroundRequest() {
  await act(async () => {
    await window.fetch('/api/conversations');
  });
}

describe('SecurityPanel password change', () => {
  afterEach(() => {
    expectSessionEnd('password_changed')();
    vi.unstubAllGlobals();
    vi.useRealTimers();
    Object.defineProperty(window, 'location', { configurable: true, value: originalLocation });
  });

  it('shows "Cambia la password" with the form inside it', async () => {
    await i18n.changeLanguage('it');
    stubServer({ status: 204 });
    renderPanel();

    const section = await screen.findByRole('region', { name: 'Cambia la password' });
    const form = within(section).getByRole('form', { name: 'Cambia la password' });
    expect(within(form).getByRole('button', { name: 'Cambia password' })).toBeTruthy();
    expect(within(form).getByLabelText('Password attuale')).toBeTruthy();
  });

  it('sends the operator to sign in after a change, which ended every session', async () => {
    await i18n.changeLanguage('en');
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const assign = atSettings();
    const sent = stubServer({ status: 204 });
    renderPanel();
    await submitChange();

    expect(await screen.findByText(tr('changed'))).toBeTruthy();
    expect(assign).not.toHaveBeenCalled();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000);
    });
    expect(assign).toHaveBeenCalledWith('/login?password_changed=1');
    expect(sent.filter((call) => call === 'POST /api/me/password')).toHaveLength(1);
  });

  // Seen live on 2026-12-03: the page said "session expired" after a change.
  it('says the password changed when a background request meets the ended session first', async () => {
    await i18n.changeLanguage('en');
    const assign = atSettings();
    stubServer({ status: 204 });
    renderPanel();
    await submitChange();
    expect(await screen.findByText(tr('changed'))).toBeTruthy();

    await backgroundRequest();
    expect(assign.mock.calls).toEqual([['/login?password_changed=1']]);
  });

  it('withdraws the reason when the change is refused, so a later expiry says expired', async () => {
    await i18n.changeLanguage('en');
    const assign = atSettings();
    stubServer({ status: 400 }, { error: 'wrong_current_password' });
    renderPanel();
    await submitChange();
    expect(await screen.findByText(tr('wrongCurrent'))).toBeTruthy();

    await backgroundRequest();
    expect(assign.mock.calls).toEqual([['/login?expired=1&next=%2Fsettings']]);
  });

  // The session was gone before the change ran, so nothing changed.
  it('says expired when the change itself meets an already ended session', async () => {
    await i18n.changeLanguage('en');
    const assign = atSettings();
    stubServer(SESSION_ENDED);
    renderPanel();
    await submitChange();
    expect(await screen.findByText(tr('failed'))).toBeTruthy();

    await backgroundRequest();
    expect(assign.mock.calls).toEqual([
      ['/login?expired=1&next=%2Fsettings'],
      ['/login?expired=1&next=%2Fsettings'],
    ]);
  });
});
