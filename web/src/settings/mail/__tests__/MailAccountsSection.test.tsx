import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../../i18n/i18n';
import type { PimAccount, PimDeviceStart, PimGoogleStart } from '../../../governance/pimApi';
import { chooseOption } from '../../../test/chooseOption';
import { mailWatchServer } from '../../../test/mailWatchServer';

// MailAccountsSection: the identity's «Posta e calendario» pane in Settings. It lists the accounts,
// each with its mail watch, and carries the add flow. One row's cases: finishing or redoing a
// sign-in on the same account, and removing it only once confirmed, since removing forgets what the
// account's mail watch decided and learned.

const listPimAccounts = vi.fn();
const createPimAccount = vi.fn();
const deletePimAccount = vi.fn();
const pimGoogleStart = vi.fn();
const pimDeviceStart = vi.fn();
const pimAuthStatus = vi.fn();
const pimAccountLinked = vi.fn();
const listPimProviderApps = vi.fn();

vi.mock('../../../governance/pimApi', async () => {
  const actual = await vi.importActual<typeof import('../../../governance/pimApi')>(
    '../../../governance/pimApi',
  );
  return {
    ...actual,
    listPimProviderApps: (...a: unknown[]) => listPimProviderApps(...a) as Promise<unknown>,
    listPimAccounts: (...a: unknown[]) => listPimAccounts(...a) as Promise<unknown>,
    createPimAccount: (...a: unknown[]) => createPimAccount(...a) as Promise<unknown>,
    deletePimAccount: (...a: unknown[]) => deletePimAccount(...a) as Promise<void>,
    pimGoogleStart: (...a: unknown[]) => pimGoogleStart(...a) as Promise<unknown>,
    pimDeviceStart: (...a: unknown[]) => pimDeviceStart(...a) as Promise<unknown>,
    pimAuthStatus: (...a: unknown[]) => pimAuthStatus(...a) as Promise<unknown>,
    pimAccountLinked: (...a: unknown[]) => pimAccountLinked(...a) as Promise<unknown>,
  };
});

// The alerts' own pane has its own tests; here it is a marker, so its fetch is not this pane's.
vi.mock('../MailAlertSection', () => ({
  MailAlertSection: () => <div data-testid="mail-alert-section" />,
}));

const { MailAccountsSection } = await import('../MailAccountsSection');

function renderSection() {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  render(
    <QueryClientProvider client={qc}>
      <MailAccountsSection />
    </QueryClientProvider>,
  );
}

const ACCOUNT: PimAccount = {
  id: 'work',
  displayName: 'Work calendar',
  provider: 'google',
  enabled: true,
  linked: true,
};
const UNFINISHED: PimAccount = { ...ACCOUNT, provider: 'outlook.com', linked: false };
const GOOGLE_START: PimGoogleStart = {
  authUrl: 'https://accounts.google.com/o/oauth2/v2/auth?client_id=x',
  redirectUri: 'https://chetto1983-aura-connect.pages.dev/google/callback/',
};
const DEVICE_START: PimDeviceStart = {
  userCode: 'ABCD-EFGH',
  verificationUrl: 'https://microsoft.com/devicelogin',
  message: 'enter the code',
  expiresIn: 900,
};

describe('MailAccountsSection', () => {
  beforeEach(() => {
    vi.resetAllMocks();
    pimAccountLinked.mockResolvedValue(false);
    listPimProviderApps.mockResolvedValue([]);
  });
  afterEach(() => {
    vi.clearAllMocks();
    vi.unstubAllGlobals();
  });

  it('ListsTheAccountsAndTheAddFlow', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [ACCOUNT] });
    renderSection();

    expect(screen.getByRole('heading', { name: 'Mail and calendar' })).toBeTruthy();
    expect(await screen.findByText('Work calendar')).toBeTruthy();
    expect(screen.getByLabelText('Email address')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Connect' })).toBeTruthy();
    expect(screen.getByTestId('mail-alert-section')).toBeTruthy();
    // IMAP is connected only through the address-and-password screen, never the full form.
    expect(screen.queryByRole('combobox', { name: 'Provider' })).toBeNull();
  });

  it('re-reads the list once the add flow has created an account', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [] });
    createPimAccount.mockResolvedValue({ ...ACCOUNT, provider: 'ics', id: 'holidays' });
    renderSection();
    await screen.findByText(/No accounts yet/i);
    const reads = listPimAccounts.mock.calls.length;

    fireEvent.click(screen.getByRole('button', { name: 'Other account type' }));
    fireEvent.change(await screen.findByLabelText(/Account ID/i), {
      target: { value: 'holidays' },
    });
    fireEvent.change(screen.getByLabelText(/Display name/i), { target: { value: 'Holidays' } });
    await chooseOption('Provider', 'ICS feed');
    fireEvent.change(screen.getByLabelText(/ICS URL/i), {
      target: { value: 'https://example.com/h.ics' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }));

    await waitFor(() => {
      expect(listPimAccounts.mock.calls.length).toBeGreaterThan(reads);
    });
  });

  it('carries the mail watch on each row, and its terms under the list', async () => {
    mailWatchServer();
    listPimAccounts.mockResolvedValue({ accounts: [ACCOUNT, { ...ACCOUNT, id: 'home' }] });
    renderSection();

    const switches = await screen.findAllByRole('switch', { name: /Mail and calendar watch for/ });
    expect(switches.map((control) => control.getAttribute('aria-checked'))).toEqual([
      'true',
      'false',
    ]);
    expect(await screen.findByText(/Digest at 18:00/)).toBeTruthy();
  });

  it('shows the empty note when there are no accounts', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [] });
    renderSection();
    expect(await screen.findByText(/No accounts yet/i)).toBeTruthy();
  });

  it('shows the offline note when the accounts query errors (503 sidecar unconfigured)', async () => {
    listPimAccounts.mockRejectedValue(new Error('HTTP 503'));
    renderSection();
    expect(await screen.findByText(/not configured on this deployment/i)).toBeTruthy();
  });

  it('says so when a removal fails', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [ACCOUNT] });
    deletePimAccount.mockRejectedValue(new Error('HTTP 502'));
    renderSection();

    fireEvent.click(await screen.findByRole('button', { name: 'Remove' }));
    fireEvent.click(screen.getByRole('button', { name: 'Remove for good' }));

    expect((await screen.findByRole('alert')).textContent).toMatch(/Couldn't remove the account/);
  });

  it('renders the configured accounts list with provider · id', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [ACCOUNT] });
    renderSection();

    expect(await screen.findByText('Work calendar')).toBeTruthy();
    expect(screen.getByText('google · work')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Sign in again' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Remove' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Disconnect' })).toBeNull();
  });

  it('signs a connected Google account in again on the same account, removing nothing', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [ACCOUNT] });
    pimGoogleStart.mockResolvedValue(GOOGLE_START);
    pimAccountLinked.mockResolvedValue(true);
    renderSection();

    fireEvent.click(await screen.findByRole('button', { name: 'Sign in again' }));

    expect(await screen.findByRole('link', { name: /Connect Google/ })).toBeTruthy();
    expect(pimGoogleStart).toHaveBeenCalledWith('work');
    expect(deletePimAccount).not.toHaveBeenCalled();
    expect(createPimAccount).not.toHaveBeenCalled();
  });

  it('signs a connected Microsoft account in again with a new code, removing nothing', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [{ ...UNFINISHED, linked: true }] });
    pimDeviceStart.mockResolvedValue(DEVICE_START);
    pimAuthStatus.mockResolvedValue({ status: 'awaiting_user', message: '' });
    renderSection();

    fireEvent.click(await screen.findByRole('button', { name: 'Sign in again' }));

    expect(await screen.findByText('ABCD-EFGH')).toBeTruthy();
    expect(pimDeviceStart).toHaveBeenCalledWith('work');
    expect(deletePimAccount).not.toHaveBeenCalled();
  });

  it('says nothing about sign-in on a connected account', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [ACCOUNT] });
    renderSection();

    await screen.findByText('Work calendar');
    expect(screen.queryByText(/Sign-in not finished/)).toBeNull();
    expect(screen.queryByRole('button', { name: 'Finish sign-in' })).toBeNull();
  });

  it('does not show an account whose sign-in never finished as connected', async () => {
    mailWatchServer();
    listPimAccounts.mockResolvedValue({ accounts: [{ ...UNFINISHED, id: 'home' }] });
    renderSection();

    expect(await screen.findByText(/Sign-in not finished/)).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Remove' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Sign in again' })).toBeNull();
    await screen.findByText(/Digest at 18:00/);
    expect(screen.queryByRole('switch', { name: /Mail and calendar watch for/ })).toBeNull();
  });

  it('Remove on an unfinished account fires the delete mutation once confirmed', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [UNFINISHED] });
    deletePimAccount.mockResolvedValue(undefined);
    renderSection();

    fireEvent.click(await screen.findByRole('button', { name: 'Remove' }));
    fireEvent.click(screen.getByRole('button', { name: 'Remove for good' }));
    await waitFor(() => {
      expect(deletePimAccount).toHaveBeenCalledWith('work');
    });
  });

  it('finishes a Microsoft sign-in on the same account, with a new code', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [UNFINISHED] });
    pimDeviceStart.mockResolvedValue(DEVICE_START);
    pimAuthStatus.mockResolvedValue({ status: 'awaiting_user', message: '' });
    renderSection();

    fireEvent.click(await screen.findByRole('button', { name: 'Finish sign-in' }));

    expect(await screen.findByText('ABCD-EFGH')).toBeTruthy();
    expect(pimDeviceStart).toHaveBeenCalledWith('work');
    expect(createPimAccount).not.toHaveBeenCalled();
  });

  it('finishes a Google sign-in on the same account', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [{ ...UNFINISHED, provider: 'google' }] });
    pimGoogleStart.mockResolvedValue(GOOGLE_START);
    renderSection();

    fireEvent.click(await screen.findByRole('button', { name: 'Finish sign-in' }));

    await waitFor(() => {
      expect(pimGoogleStart).toHaveBeenCalledWith('work');
    });
    expect(createPimAccount).not.toHaveBeenCalled();
  });

  it('lets a failed sign-in start be tried again from the row', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [UNFINISHED] });
    pimDeviceStart.mockRejectedValueOnce(new Error('HTTP 502'));
    pimDeviceStart.mockResolvedValue(DEVICE_START);
    pimAuthStatus.mockResolvedValue({ status: 'awaiting_user', message: '' });
    renderSection();

    fireEvent.click(await screen.findByRole('button', { name: 'Finish sign-in' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Retry sign-in' }));

    expect(await screen.findByText('ABCD-EFGH')).toBeTruthy();
  });

  it('offers no sign-in on a provider with nothing to sign in to', async () => {
    listPimAccounts.mockResolvedValue({
      accounts: [{ ...ACCOUNT, provider: 'imap', linked: null }],
    });
    renderSection();

    await screen.findByText('Work calendar');
    expect(screen.queryByRole('button', { name: 'Finish sign-in' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Sign in again' })).toBeNull();
    expect(screen.getByRole('button', { name: 'Remove' })).toBeTruthy();
  });

  it('Remove asks first, and says what the watch loses', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [ACCOUNT] });
    deletePimAccount.mockResolvedValue(undefined);
    renderSection();

    fireEvent.click(await screen.findByRole('button', { name: 'Remove' }));

    expect(screen.getByText(/decided and learned/)).toBeTruthy();
    expect(deletePimAccount).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('button', { name: 'Remove for good' }));
    await waitFor(() => {
      expect(deletePimAccount).toHaveBeenCalledWith('work');
    });
  });

  it.each<[string, PimAccount, string | null]>([
    ['a connected sign-in', ACCOUNT, 'Sign in again'],
    ['an unfinished sign-in', UNFINISHED, 'Finish sign-in'],
    ['an IMAP mailbox', { ...ACCOUNT, provider: 'imap', linked: null }, 'Change password'],
    ['a calendar feed', { ...ACCOUNT, provider: 'ics', linked: null }, null],
  ])('Remove on %s names only a control the row has', async (_kind, acct, control) => {
    listPimAccounts.mockResolvedValue({ accounts: [acct] });
    renderSection();

    fireEvent.click(await screen.findByRole('button', { name: 'Remove' }));

    const lost =
      'Removing the account deletes what the mail and calendar watch decided and learned for it.';
    const warning = screen.getByText(/decided and learned/);
    expect(warning.textContent).toBe(control === null ? lost : `${lost} Use “${control}” instead.`);
    if (control !== null) expect(screen.getByRole('button', { name: control })).toBeTruthy();
  });

  it('Cancel keeps the account and its watch', async () => {
    listPimAccounts.mockResolvedValue({ accounts: [ACCOUNT] });
    renderSection();

    fireEvent.click(await screen.findByRole('button', { name: 'Remove' }));
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));

    expect(screen.queryByText(/decided and learned/)).toBeNull();
    expect(deletePimAccount).not.toHaveBeenCalled();
  });
});
