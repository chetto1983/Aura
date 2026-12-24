import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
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
// Each regenerate replaces the set, as Authula's UpdateBackupCodes does.
const regeneratedCodes = (round: number) =>
  Array.from({ length: 10 }, (_, i) => `new${String(round)}-${String(i)}`);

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

interface FakeOptions {
  readonly enabled?: boolean;
  readonly meStatus?: number;
  readonly enableStatus?: number;
  readonly verifyStatus?: number;
}

// fakeAuthula keeps the state Authula would: each enable replaces the pending secret, a verify
// passes only with the current secret's code, regenerate and disable answer 400 when TOTP is off
// (ErrTOTPNotEnabled). `server.refuse` forces a status on a route, as an expired session's 401.
function fakeAuthula({
  enabled = false,
  meStatus = 200,
  enableStatus = 200,
  verifyStatus,
}: FakeOptions = {}) {
  const sent: SentRequest[] = [];
  const server = {
    enabled,
    meStatus,
    enables: 0,
    current: '',
    regenerations: 0,
    refuse: {} as Partial<Record<'regenerate' | 'disable', number>>,
  };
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
        if (server.meStatus !== 200) {
          return json({ error: 'account state unavailable' }, server.meStatus);
        }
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
      if (url === '/auth/totp/generate-backup-codes') {
        const status = server.refuse.regenerate ?? (server.enabled ? 200 : 400);
        if (status !== 200) return json({ message: 'refused' }, status);
        server.regenerations += 1;
        return json({ backup_codes: regeneratedCodes(server.regenerations) });
      }
      if (url === '/auth/totp/disable') {
        const status = server.refuse.disable ?? (server.enabled ? 200 : 400);
        if (status !== 200) return json({ message: 'refused' }, status);
        server.enabled = false;
        return json({ message: 'totp authentication disabled' });
      }
      return json({}, 404);
    }),
  );
  return { sent, server };
}

function newClient() {
  return new QueryClient({ defaultOptions: { queries: { retry: false } } });
}

function renderPanel(client = newClient()) {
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

// Every place a secret could leak from the page: storage, the URL, Aura's /api/* and the console.
function watchForLeaks() {
  const setItem = vi.spyOn(Storage.prototype, 'setItem');
  const consoleSpies = (['log', 'info', 'warn', 'error', 'debug'] as const).map((level) =>
    vi.spyOn(console, level).mockImplementation(() => undefined),
  );
  const href = window.location.href;
  return (sent: readonly SentRequest[], secrets: readonly string[]) => {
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
  };
}

// Both clicks land before React re-renders, so the button is not yet disabled for the second:
// only the in-flight guard stops it.
function clickTwiceBeforeRender(button: HTMLElement) {
  act(() => {
    button.click();
    button.click();
  });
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

  it('is two named cards, with no heading that repeats the page', async () => {
    fakeAuthula();
    renderPanel();
    await enableButton();
    expect(screen.getAllByRole('heading').map((h) => h.textContent)).toEqual([
      tr('settings.security.totp.title'),
      tr('settings.security.password.title'),
    ]);
  });

  it.each([
    ['answers', 200],
    ['fails', 503],
  ])('keeps the codes on screen when a re-read of /api/me %s', async (_case, status) => {
    const { server } = fakeAuthula();
    const client = newClient();
    renderPanel(client);
    await startActivation();
    const first = codesFor(SECRETS[0])[0] ?? '';
    server.meStatus = status;
    await act(() => client.refetchQueries({ queryKey: ['me'] }));
    expect(screen.getByText(first)).toBeTruthy();
    server.enabled = true;
    await act(() => client.refetchQueries({ queryKey: ['me'] }));
    expect(screen.getByText(first)).toBeTruthy();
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

  // A gone session also gets Authula's 401; /api/me's Session-401 is what reaches sign-in.
  it.each([
    [401, true],
    [400, false],
  ])('a verify %i re-reads /api/me: %s', async (status, rereads) => {
    const { sent } = fakeAuthula({ verifyStatus: status });
    renderPanel();
    await startActivation();
    const meReads = sent.filter((req) => req.url.endsWith('/api/me')).length;
    typeCode('123456');

    expect(await screen.findByText(tr('settings.security.totp.wrongCode'))).toBeTruthy();
    await waitFor(() => {
      const now = sent.filter((req) => req.url.endsWith('/api/me')).length;
      expect(now > meReads).toBe(rereads);
    });
  });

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
    clickTwiceBeforeRender(await enableButton());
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
    const expectNoLeak = watchForLeaks();
    const { sent } = fakeAuthula();
    renderPanel();
    await startActivation();
    typeCode('111111');
    await screen.findByText(tr('settings.security.totp.enabledNotice'));

    expectNoLeak(sent, [SECRETS[0], uriFor(SECRETS[0]), ...codesFor(SECRETS[0]), '111111']);
  });
});

const regenerateButton = () =>
  screen.findByRole('button', { name: tr('settings.security.totp.regenerate') });
const backupList = () =>
  screen.queryByRole('list', { name: tr('settings.security.totp.backup.title') });
const requestsTo = (sent: readonly SentRequest[], route: string) =>
  sent.filter((req) => req.url === `/auth/totp/${route}`);

async function openTurnOff() {
  fireEvent.click(
    await screen.findByRole('button', { name: tr('settings.security.totp.disable') }),
  );
  return screen.findByRole('dialog');
}

function confirmTurnOff(dialog: HTMLElement) {
  return within(dialog).getByRole('button', { name: tr('settings.security.totp.disable') });
}

async function expectStillOn() {
  expect(await screen.findByText(tr('settings.security.totp.actionFailed'))).toBeTruthy();
  expect(screen.getByText(tr('settings.security.totp.statusOn'))).toBeTruthy();
  expect(screen.queryByText(tr('settings.security.totp.statusOff'))).toBeNull();
  expect(screen.queryByRole('button', { name: tr('settings.security.totp.enable') })).toBeNull();
}

describe('SecurityPanel with two-step sign-in on', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('offers new backup codes and turning it off, not turning it on', async () => {
    fakeAuthula({ enabled: true });
    renderPanel();

    expect(await regenerateButton()).toBeTruthy();
    expect(screen.getByRole('button', { name: tr('settings.security.totp.disable') })).toBeTruthy();
    expect(screen.getByText(tr('settings.security.totp.statusOn'))).toBeTruthy();
    expect(screen.queryByRole('button', { name: tr('settings.security.totp.enable') })).toBeNull();
  });

  it('shows the ten new codes from /auth/totp/generate-backup-codes, with copy and download', async () => {
    const { sent } = fakeAuthula({ enabled: true });
    renderPanel();
    fireEvent.click(await regenerateButton());

    expect(await screen.findByText(tr('settings.security.totp.regeneratedNotice'))).toBeTruthy();
    const codes = screen.getByRole('list', { name: tr('settings.security.totp.backup.title') });
    const items = within(codes).getAllByRole('listitem');
    expect(items.map((item) => item.textContent)).toEqual(regeneratedCodes(1));
    expect(
      screen.getByRole('button', { name: tr('settings.security.totp.backup.copy') }),
    ).toBeTruthy();
    expect(
      screen.getByRole('button', { name: tr('settings.security.totp.backup.download') }),
    ).toBeTruthy();
    const [regenerate] = requestsTo(sent, 'generate-backup-codes');
    expect(regenerate?.method).toBe('POST');
    expect(regenerate?.headers['X-AUTHULA-CSRF-TOKEN']).toBe(CSRF);
  });

  it('forgets the new codes when the section is left', async () => {
    fakeAuthula({ enabled: true });
    const client = newClient();
    const first = renderPanel(client);
    fireEvent.click(await regenerateButton());
    await screen.findByText(tr('settings.security.totp.regeneratedNotice'));
    first.unmount();

    renderPanel(client);

    expect(await regenerateButton()).toBeTruthy();
    expect(backupList()).toBeNull();
    expect(screen.queryByText(regeneratedCodes(1)[0] ?? '')).toBeNull();
  });

  it.each([401, 403])(
    'keeps the earlier codes and shows the failure when regenerate answers %i',
    async (status) => {
      const { server } = fakeAuthula({ enabled: true });
      renderPanel();
      fireEvent.click(await regenerateButton());
      await screen.findByText(regeneratedCodes(1)[0] ?? '');
      server.refuse.regenerate = status;

      fireEvent.click(await regenerateButton());

      await expectStillOn();
      expect(screen.getByText(regeneratedCodes(1)[0] ?? '')).toBeTruthy();
    },
  );

  it('sends nothing when the turn-off confirm is cancelled', async () => {
    const { sent } = fakeAuthula({ enabled: true });
    renderPanel();
    const dialog = await openTurnOff();
    expect(within(dialog).getByText(tr('settings.security.totp.disableTitle'))).toBeTruthy();

    fireEvent.click(
      within(dialog).getByRole('button', { name: tr('settings.security.totp.cancel') }),
    );

    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(requestsTo(sent, 'disable')).toHaveLength(0);
    expect(screen.getByText(tr('settings.security.totp.statusOn'))).toBeTruthy();
  });

  it('turns it off after the confirm, forgets the new codes and reads /api/me again', async () => {
    const { sent } = fakeAuthula({ enabled: true });
    renderPanel();
    fireEvent.click(await regenerateButton());
    await screen.findByText(tr('settings.security.totp.regeneratedNotice'));
    const meReads = sent.filter((req) => req.url.endsWith('/api/me')).length;

    fireEvent.click(confirmTurnOff(await openTurnOff()));

    expect(await screen.findByText(tr('settings.security.totp.disabledNotice'))).toBeTruthy();
    expect(screen.getByText(tr('settings.security.totp.statusOff'))).toBeTruthy();
    expect(
      await screen.findByRole('button', { name: tr('settings.security.totp.enable') }),
    ).toBeTruthy();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(backupList()).toBeNull();
    const [disable] = requestsTo(sent, 'disable');
    expect(disable?.method).toBe('POST');
    expect(disable?.headers['X-AUTHULA-CSRF-TOKEN']).toBe(CSRF);
    await waitFor(() => {
      expect(sent.filter((req) => req.url.endsWith('/api/me')).length).toBeGreaterThan(meReads);
    });
  });

  it('sends one disable however fast the confirm is pressed', async () => {
    const { sent } = fakeAuthula({ enabled: true });
    renderPanel();
    clickTwiceBeforeRender(confirmTurnOff(await openTurnOff()));

    await screen.findByText(tr('settings.security.totp.disabledNotice'));
    expect(requestsTo(sent, 'disable')).toHaveLength(1);
  });

  it.each([400, 401, 403])(
    'stays on and shows the failure when disable answers %i',
    async (status) => {
      const { server } = fakeAuthula({ enabled: true });
      server.refuse.disable = status;
      renderPanel();

      fireEvent.click(confirmTurnOff(await openTurnOff()));

      await expectStillOn();
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(screen.queryByText(tr('settings.security.totp.disabledNotice'))).toBeNull();
    },
  );

  it('follows /api/me when disable is refused because another tab turned it off', async () => {
    const { server } = fakeAuthula({ enabled: true });
    renderPanel();
    const dialog = await openTurnOff();
    server.enabled = false;

    fireEvent.click(confirmTurnOff(dialog));

    expect(await screen.findByText(tr('settings.security.totp.actionFailed'))).toBeTruthy();
    expect(await screen.findByText(tr('settings.security.totp.statusOff'))).toBeTruthy();
    expect(await enableButton()).toBeTruthy();
  });

  it('follows /api/me over what this page turned it to once a later action is refused', async () => {
    const { server } = fakeAuthula();
    renderPanel();
    await startActivation();
    typeCode('111111');
    await screen.findByText(tr('settings.security.totp.enabledNotice'));
    server.enabled = false;

    fireEvent.click(await regenerateButton());

    expect(await screen.findByText(tr('settings.security.totp.statusOff'))).toBeTruthy();
    expect(screen.queryByText(tr('settings.security.totp.statusOn'))).toBeNull();
  });

  it('keeps what this page turned it to when the re-read after a refusal fails', async () => {
    const { server } = fakeAuthula();
    renderPanel();
    await startActivation();
    // /api/me fails from here on, so only this page knows it is on.
    server.meStatus = 503;
    typeCode('111111');
    await screen.findByText(tr('settings.security.totp.enabledNotice'));
    server.refuse.regenerate = 401;

    fireEvent.click(await regenerateButton());

    await expectStillOn();
  });

  it('keeps the new codes out of storage, the URL, /api/* and the console', async () => {
    const expectNoLeak = watchForLeaks();
    const { sent } = fakeAuthula({ enabled: true });
    renderPanel();
    fireEvent.click(await regenerateButton());
    await screen.findByText(tr('settings.security.totp.regeneratedNotice'));
    fireEvent.click(confirmTurnOff(await openTurnOff()));
    await screen.findByText(tr('settings.security.totp.disabledNotice'));

    expectNoLeak(sent, regeneratedCodes(1));
  });
});
