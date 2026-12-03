import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import { SecurityPanel } from '../SecurityPanel';

// The Settings mount of the password change: the form itself is PasswordChangeForm's tests.

const originalLocation = window.location;

function stubServer() {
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
      return Promise.resolve(
        new Response(null, { status: url === '/api/me/password' ? 204 : 404 }),
      );
    }),
  );
  return sent;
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

describe('SecurityPanel password change', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
    Object.defineProperty(window, 'location', { configurable: true, value: originalLocation });
  });

  it('shows "Cambia la password" with the form inside it', async () => {
    await i18n.changeLanguage('it');
    stubServer();
    renderPanel();

    const section = await screen.findByRole('region', { name: 'Cambia la password' });
    const form = within(section).getByRole('form', { name: 'Cambia la password' });
    expect(within(form).getByRole('button', { name: 'Cambia password' })).toBeTruthy();
    expect(within(form).getByLabelText('Password attuale')).toBeTruthy();
  });

  it('sends the operator to sign in after a change, which ended every session', async () => {
    await i18n.changeLanguage('en');
    vi.useFakeTimers({ shouldAdvanceTime: true });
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
    const sent = stubServer();
    renderPanel();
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

    expect(await screen.findByText(tr('changed'))).toBeTruthy();
    expect(assign).not.toHaveBeenCalled();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000);
    });
    expect(assign).toHaveBeenCalledWith('/login');
    expect(sent.filter((call) => call === 'POST /api/me/password')).toHaveLength(1);
  });
});
