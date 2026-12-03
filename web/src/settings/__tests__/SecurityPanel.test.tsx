import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import { SecurityPanel } from '../SecurityPanel';
import { enableTotp } from '../securityApi';

// The section drives Authula's own /auth/totp/* routes. What a mocked fetch can prove here: the
// CSRF header rides every POST, the phases follow what Authula answers, and the key, the URI and
// the backup codes never leave the component (no storage, no URL, no /api/* call, no console).

const CSRF = 'csrf-token-test';
const SECRETS = ['JBSWY3DPEHPK3PXPJBSWY3DP', 'KRSXG5CTMVRXEZLUKRSXG5CT'] as const;
// The code each secret's authenticator shows now; Authula accepts only the current secret's.
const CODE_FOR: Record<string, string> = { [SECRETS[0]]: '111111', [SECRETS[1]]: '222222' };
const uriFor = (secret: string) =>
  `otpauth://totp/Aura:ada@example.com?secret=${secret}&issuer=Aura&digits=6&period=30`;
const codesFor = (secret: string) =>
  Array.from({ length: 10 }, (_, i) => `${secret.slice(0, 4).toLowerCase()}-${String(i)}000`);

interface SentRequest {
  readonly url: string;
  readonly method: string;
  readonly headers: Record<string, string>;
  readonly body: string;
}

function urlOf(input: RequestInfo | URL): string {
  return typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
}

function json(body: unknown, status = 200): Promise<Response> {
  return Promise.resolve(new Response(JSON.stringify(body), { status }));
}

// fakeAuthula keeps the state Authula would: each enable replaces the pending secret, and a verify
// passes only with the current secret's code (or answers the status a test forces).
function fakeAuthula({
  meStatus = 200,
  enableStatus = 200,
  verifyStatus,
}: { meStatus?: number; enableStatus?: number; verifyStatus?: number } = {}) {
  const sent: SentRequest[] = [];
  const server = { enabled: false, enables: 0, current: '' };
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = urlOf(input);
      const body = typeof init?.body === 'string' ? init.body : '';
      sent.push({
        url,
        method: (init?.method ?? 'GET').toUpperCase(),
        headers: (init?.headers ?? {}) as Record<string, string>,
        body,
      });
      if (url.endsWith('/api/me')) {
        if (meStatus !== 200) return json({ error: 'account state unavailable' }, meStatus);
        return json({
          identity_id: 'ada',
          capabilities: ['agent.run'],
          totp_enabled: server.enabled,
        });
      }
      if (url.endsWith('/api/auth/config')) {
        return json({
          provider: 'authula',
          auth_base_path: '/auth',
          csrf_header_name: 'X-AUTHULA-CSRF-TOKEN',
          csrf_cookie_name: '__Host-authula_csrf_token',
          csrf_token: CSRF,
        });
      }
      if (url === '/auth/totp/enable') {
        if (enableStatus !== 200) return json({ message: 'refused' }, enableStatus);
        server.current = SECRETS[server.enables % SECRETS.length] ?? '';
        server.enables += 1;
        return json({ totp_uri: uriFor(server.current), backup_codes: codesFor(server.current) });
      }
      if (url === '/auth/totp/verify') {
        const { code } = JSON.parse(body) as { code: string };
        const status = verifyStatus ?? (code === CODE_FOR[server.current] ? 200 : 401);
        if (status === 200) server.enabled = true;
        return json(status === 200 ? { user: {}, session: {} } : { message: 'invalid' }, status);
      }
      return json({}, 404);
    }),
  );
  return { sent, server };
}

function renderPanel() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <SecurityPanel />
    </QueryClientProvider>,
  );
}

const tr = (key: string) => i18n.t(key);
const enableButton = () =>
  screen.findByRole('button', { name: tr('settings.security.totp.enable') });

async function startActivation() {
  fireEvent.click(await enableButton());
  await screen.findByRole('img', { name: tr('settings.security.totp.qrLabel') });
}

function typeCode(code: string) {
  fireEvent.change(screen.getByLabelText(tr('settings.security.totp.codeLabel')), {
    target: { value: code },
  });
  fireEvent.click(screen.getByRole('button', { name: tr('settings.security.totp.confirm') }));
}

describe('SecurityPanel two-step sign-in', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('offers to turn it on when /api/me says it is off', async () => {
    fakeAuthula();
    renderPanel();

    expect(await enableButton()).toBeTruthy();
    expect(screen.getByText(tr('settings.security.totp.statusOff'))).toBeTruthy();
  });

  it('offers nothing when the account state cannot be read', async () => {
    fakeAuthula({ meStatus: 503 });
    renderPanel();

    expect(await screen.findByText(tr('settings.security.totp.statusUnknown'))).toBeTruthy();
    expect(screen.queryByRole('button', { name: tr('settings.security.totp.enable') })).toBeNull();
  });

  it('shows the QR, the key and ten backup codes from /auth/totp/enable, sent with the CSRF header', async () => {
    const { sent } = fakeAuthula();
    renderPanel();
    await startActivation();

    const enable = sent.find((req) => req.url === '/auth/totp/enable');
    expect(enable?.method).toBe('POST');
    expect(enable?.headers['X-AUTHULA-CSRF-TOKEN']).toBe(CSRF);
    const qr = screen.getByRole('img', { name: tr('settings.security.totp.qrLabel') });
    expect(qr.tagName.toLowerCase()).toBe('svg');
    expect(screen.getByText('JBSW Y3DP EHPK 3PXP JBSW Y3DP')).toBeTruthy();
    const codes = screen.getByRole('list', { name: tr('settings.security.totp.backup.title') });
    expect(within(codes).getAllByRole('listitem')).toHaveLength(10);
    const code = screen.getByLabelText(tr('settings.security.totp.codeLabel'));
    expect(code.getAttribute('inputmode')).toBe('numeric');
    expect(code.getAttribute('autocomplete')).toBe('one-time-code');
    expect(code.getAttribute('maxlength')).toBe('6');
    expect(code.hasAttribute('aria-invalid')).toBe(false);
  });

  it('turns it on when Authula accepts the code, without the secret staying on screen', async () => {
    const { sent } = fakeAuthula();
    renderPanel();
    await startActivation();
    typeCode('111111');

    expect(await screen.findByText(tr('settings.security.totp.enabledNotice'))).toBeTruthy();
    expect(screen.getByText(tr('settings.security.totp.statusOn'))).toBeTruthy();
    const verify = sent.find((req) => req.url === '/auth/totp/verify');
    expect(JSON.parse(verify?.body ?? '{}')).toEqual({ code: '111111', trust_device: false });
    expect(verify?.headers['X-AUTHULA-CSRF-TOKEN']).toBe(CSRF);
    expect(screen.queryByText('JBSW Y3DP EHPK 3PXP JBSW Y3DP')).toBeNull();
    expect(screen.queryByRole('button', { name: tr('settings.security.totp.enable') })).toBeNull();
    // /api/me is read again, so a later visit does not offer "turn on" over the enabled record.
    await waitFor(() => {
      expect(sent.filter((req) => req.url.endsWith('/api/me')).length).toBeGreaterThan(1);
    });
  });

  it.each([400, 401])(
    'keeps the form with the wrong-code error when verify answers %i',
    async (status) => {
      fakeAuthula({ verifyStatus: status });
      renderPanel();
      await startActivation();
      typeCode('123456');

      expect(await screen.findByText(tr('settings.security.totp.wrongCode'))).toBeTruthy();
      const code = screen.getByLabelText(tr('settings.security.totp.codeLabel'));
      expect(code.getAttribute('aria-invalid')).toBe('true');
      expect(screen.getByRole('img', { name: tr('settings.security.totp.qrLabel') })).toBeTruthy();
      expect(screen.queryByText(tr('settings.security.totp.statusOn'))).toBeNull();
    },
  );

  it('a stale enable shows the wrong-code error', async () => {
    const { server } = fakeAuthula();
    renderPanel();
    await startActivation();
    // A second tab presses "turn on" too: Authula replaces the pending secret.
    await enableTotp();
    expect(server.current).toBe(SECRETS[1]);

    typeCode(CODE_FOR[SECRETS[0]] ?? '');

    expect(await screen.findByText(tr('settings.security.totp.wrongCode'))).toBeTruthy();
    expect(server.enabled).toBe(false);
    expect(screen.queryByText(tr('settings.security.totp.statusOn'))).toBeNull();
  });

  it('starts one activation however fast "turn on" is pressed', async () => {
    const { sent } = fakeAuthula();
    renderPanel();
    const button = await enableButton();
    fireEvent.click(button);
    fireEvent.click(button);
    await screen.findByRole('img', { name: tr('settings.security.totp.qrLabel') });

    expect(sent.filter((req) => req.url === '/auth/totp/enable')).toHaveLength(1);
  });

  it('shows a failure and no setup when enable is refused', async () => {
    fakeAuthula({ enableStatus: 400 });
    renderPanel();
    fireEvent.click(await enableButton());

    expect(await screen.findByText(tr('settings.security.totp.actionFailed'))).toBeTruthy();
    expect(screen.queryByRole('img', { name: tr('settings.security.totp.qrLabel') })).toBeNull();
    expect(await enableButton()).toBeTruthy();
  });

  it('keeps the key, the URI and the codes out of storage, the URL, /api/* and the console', async () => {
    const setItem = vi.spyOn(Storage.prototype, 'setItem');
    const consoleSpies = (['log', 'info', 'warn', 'error', 'debug'] as const).map((level) =>
      vi.spyOn(console, level).mockImplementation(() => undefined),
    );
    const href = window.location.href;
    const { sent } = fakeAuthula();
    renderPanel();
    await startActivation();
    typeCode('111111');
    await screen.findByText(tr('settings.security.totp.enabledNotice'));

    const secrets = [SECRETS[0], uriFor(SECRETS[0]), ...codesFor(SECRETS[0]), '111111'];
    expect(setItem).not.toHaveBeenCalled();
    expect(window.location.href).toBe(href);
    for (const req of sent.filter((r) => r.url.includes('/api/'))) {
      for (const secret of secrets) {
        expect(req.url + req.body).not.toContain(secret);
      }
    }
    for (const spy of consoleSpies) {
      for (const secret of secrets) {
        expect(JSON.stringify(spy.mock.calls)).not.toContain(secret);
      }
    }
  });
});
