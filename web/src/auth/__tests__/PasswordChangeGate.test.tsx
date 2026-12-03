import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../../i18n/i18n';
import { PasswordChangeGate } from '../PasswordChangeGate';

const originalLocation = window.location;

function stubMe(passwordChangeRequired: boolean) {
  const calls: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      calls.push(`${(init?.method ?? 'GET').toUpperCase()} ${url}`);
      if (url === '/api/me') {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              identity_id: 'ada',
              capabilities: [],
              totp_enabled: false,
              password_change_required: passwordChangeRequired,
            }),
            { status: 200 },
          ),
        );
      }
      return Promise.resolve(new Response(null, { status: 204 }));
    }),
  );
  return calls;
}

function renderGate() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <PasswordChangeGate>
          <p>the cockpit</p>
        </PasswordChangeGate>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const tr = (key: string) => i18n.t(`settings.security.password.${key}`);

describe('PasswordChangeGate', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
    Object.defineProperty(window, 'location', { configurable: true, value: originalLocation });
  });

  it('renders only the change form while the password must change', async () => {
    stubMe(true);
    renderGate();
    expect(await screen.findByRole('heading', { name: tr('requiredTitle') })).toBeTruthy();
    expect(screen.getByRole('form', { name: tr('title') })).toBeTruthy();
    expect(screen.queryByText('the cockpit')).toBeNull();
  });

  it('renders the cockpit when the password is the person’s own', async () => {
    stubMe(false);
    renderGate();
    expect(await screen.findByText('the cockpit')).toBeTruthy();
    expect(screen.queryByRole('form', { name: tr('title') })).toBeNull();
  });

  it('renders the cockpit when /api/me cannot be read: the server gate still refuses its routes', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'account state unavailable' }), { status: 503 }),
        ),
      ),
    );
    renderGate();
    expect(await screen.findByText('the cockpit')).toBeTruthy();
    expect(screen.queryByRole('form', { name: tr('title') })).toBeNull();
  });

  it('shows neither while /api/me is still loading', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => undefined)),
    );
    renderGate();
    expect(screen.queryByText('the cockpit')).toBeNull();
    expect(screen.queryByRole('form', { name: tr('title') })).toBeNull();
  });

  it('reloads the sign-in page after the change', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const assign = vi.fn();
    Object.defineProperty(window, 'location', {
      configurable: true,
      value: {
        origin: originalLocation.origin,
        href: `${originalLocation.origin}/`,
        pathname: '/',
        search: '',
        assign,
      },
    });
    const calls = stubMe(true);
    renderGate();
    fireEvent.change(await screen.findByLabelText(tr('currentLabel')), {
      target: { value: 'admin-set-Secret1' },
    });
    fireEvent.change(screen.getByLabelText(tr('newLabel')), {
      target: { value: 'chosen-by-me-Secret2' },
    });
    fireEvent.change(screen.getByLabelText(tr('confirmLabel')), {
      target: { value: 'chosen-by-me-Secret2' },
    });
    fireEvent.submit(screen.getByRole('form', { name: tr('title') }));
    await screen.findByRole('status');
    // The async advance lets the passive effect that arms the notice timer run first: the notice
    // arrived from a fetch resolved outside act.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3000);
    });
    expect(assign).toHaveBeenCalledWith('/login?password_changed=1');
    expect(calls).toContain('POST /api/me/password');
  });
});
