import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import '../../i18n/i18n';
import { switchableMatchMedia } from '../../test/mediaQuery';
import { servePhone, serveSettings } from '../../test/settingsServer';
import SettingsWorkspace from '../SettingsWorkspace';

// The panels have their own tests and their own requests; here they are markers, so that this suite
// reads what is the workspace's own: the list and the page on a phone and on a desktop, which page
// holds which panel, and where the focus and the scroll go.
vi.mock('../IdentityRoster', () => ({ IdentityRoster: () => <div>Roster panel</div> }));
vi.mock('../admin/SpendingPage', () => ({ SpendingPage: () => <div>Spend panel</div> }));
vi.mock('../StandingApprovalsPanel', () => ({
  StandingApprovalsPanel: () => <div>Approvals panel</div>,
}));
vi.mock('../admin/ModelsPage', () => ({
  ModelsPage: () => <div>Models panel</div>,
}));
vi.mock('../ModelSettingsPanel', () => ({
  ModelSettingsPanel: ({
    groups,
    omit,
  }: {
    groups: readonly string[];
    omit?: ReadonlySet<string>;
  }) => <div>{`Settings of ${groups.join()} without ${[...(omit ?? [])].join()}`}</div>,
}));
vi.mock('../TelegramSettingsPanel', () => ({
  TelegramSettingsPanel: () => <div>Telegram panel</div>,
}));
vi.mock('../TelegramLinkedAccounts', () => ({
  TelegramLinkedAccounts: () => <div>Telegram accounts panel</div>,
}));
vi.mock('../SharedLinksSection', () => ({ SharedLinksSection: () => <div>Links panel</div> }));
vi.mock('../SecurityPanel', () => ({ SecurityPanel: () => <div>Security panel</div> }));
vi.mock('../remoteAccess/RemoteAccessPanel', () => ({
  RemoteAccessPanel: () => <div>Remote access panel</div>,
}));
vi.mock('../mail/MailSettingsSection', () => ({
  MailSettingsSection: () => <div>Mail panel</div>,
}));

const ADMIN = ['identity.create', 'agent.run', 'governance.write'];
// Every identity holds governance.write; what a member lacks is identity.create.
const MEMBER = ['agent.run', 'governance.write'];

const SETTINGS = { pathname: '/', state: { surface: 'settings' } };
const at = (settings: string) => ({ pathname: '/', state: { surface: 'settings', settings } });

/** What /api/auth/config answers; a number is a failure's status. */
const AUTHULA: Record<string, unknown> | number = { provider: 'authula' };

function draw(
  capabilities: readonly string[],
  {
    entry = SETTINGS,
    config = AUTHULA,
    strict = false,
    onCreateIdentity = vi.fn(),
    client = new QueryClient({ defaultOptions: { queries: { retry: false } } }),
  } = {},
) {
  const { asked } = serveSettings({
    '/api/auth/config': config,
    '/api/push/key': { publicKey: 'BKey' },
    '/api/profile': { name: 'Ada' },
    '/api/mail-alert': { enabled: false, sentence: '', memory: false, documents: false },
    '/api/settings': { restart_required: false, settings: [] },
    '/api/settings/remote-access': { enabled: false, phase: 'disabled' },
    '/api/settings/chatgpt/status': { connected: false, status: 'disconnected' },
    '/api/admin/identities': { identities: [] },
  });
  // As in the cockpit, where PasswordChangeGate has read /api/me before any page mounts.
  client.setQueryData(['me'], { identity_id: 'local', capabilities });
  const router = createMemoryRouter(
    [{ path: '*', element: <SettingsWorkspace onCreateIdentity={onCreateIdentity} /> }],
    { initialEntries: [{ pathname: '/', state: { surface: 'chat' } }, entry], initialIndex: 1 },
  );
  const app = (
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  );
  const view = render(strict ? <StrictMode>{app}</StrictMode> : app);
  return { ...view, asked, client, router };
}

const list = () => screen.queryByRole('navigation', { name: 'Settings' });
const row = (name: string) => screen.getByRole('button', { name });
/** The open page, named with its title. On a phone the title itself is in the shell's bar. */
const page = (name: string) => screen.queryByRole('region', { name });
const anyPage = () => document.querySelector('section[tabindex="-1"]');
const title = () => screen.queryByRole('heading', { level: 1 });

async function press(name: string) {
  fireEvent.click(await screen.findByRole('button', { name }));
  await waitFor(() => {
    expect(anyPage()).toHaveAccessibleName(name);
  });
}
async function back(router: ReturnType<typeof draw>['router']) {
  await act(() => router.navigate(-1));
}

describe('SettingsWorkspace', () => {
  beforeEach(() => {
    localStorage.clear();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  describe('on a phone', () => {
    beforeEach(() => {
      servePhone(true);
    });

    it('shows the list, or the page of the row pressed, never both', async () => {
      const { router } = draw(MEMBER);
      expect(list()).toBeInTheDocument();
      expect(anyPage()).toBeNull();
      await press("Aura's permissions");
      expect(list()).toBeNull();
      expect(screen.getByText('Approvals panel')).toBeInTheDocument();
      // The bar has the page's only title.
      expect(title()).toBeNull();
      await back(router);
      expect(list()).toBeInTheDocument();
      expect(anyPage()).toBeNull();
      expect(screen.queryByText('Approvals panel')).toBeNull();
    });

    it('sends the focus to the page, and on the way back to the row, where the list was', async () => {
      const { router, container } = draw(MEMBER, { strict: true });
      const scroller = () => container.querySelector('[data-settings-list]');
      const before = scroller();
      if (before === null) throw new Error('no list');
      before.scrollTop = 300;
      await press('Shared links');
      expect(page('Shared links')).toHaveFocus();
      await back(router);
      expect(row('Shared links')).toHaveFocus();
      expect(scroller()).not.toBe(before);
      expect(scroller()?.scrollTop).toBe(300);
    });

    it('brings into view the row of Notifications it goes back to', async () => {
      const { router } = draw(MEMBER);
      await press('Notifications');
      await press('Reminders and results');
      const focused = vi.spyOn(HTMLElement.prototype, 'focus');
      await back(router);
      expect(row('Reminders and results')).toHaveFocus();
      expect(focused.mock.lastCall).toEqual([{ preventScroll: false }]);
      // The list is put back where it was, and the focus moves nothing there.
      await back(router);
      expect(row('Notifications')).toHaveFocus();
      expect(focused.mock.lastCall).toEqual([{ preventScroll: true }]);
    });

    it('goes from the words to the switch, and focuses the page when their row is held', async () => {
      const { router } = draw(MEMBER, { entry: at('mail') });
      act(() => {
        void router.navigate('/', { state: { surface: 'settings', settings: 'mail-alerts' } });
      });
      await screen.findByText('The important mail alerts are off.');
      fireEvent.click(screen.getByRole('button', { name: 'Notifications' }));
      await waitFor(() => {
        expect(page('Notifications')).toHaveFocus();
      });
      await back(router);
      expect(page('Mail and calendar')).toBeInTheDocument();
    });

    it('leaves the focus alone at the start', () => {
      draw(MEMBER, { entry: at('sharing') });
      expect(page('Shared links')).toBeInTheDocument();
      expect(document.body).toHaveFocus();
    });

    it('opens the first row on two quick presses of two', async () => {
      const { router } = draw(MEMBER);
      const [first, second] = [row('Shared links'), row('Your profile')];
      fireEvent.click(first);
      fireEvent.click(second);
      await waitFor(() => {
        expect(anyPage()).toBeInTheDocument();
      });
      expect(anyPage()).toHaveAccessibleName('Shared links');
      await back(router);
      expect(list()).toBeInTheDocument();
    });
  });

  describe('on a desktop', () => {
    it('shows the list beside Notifications until another page is opened', async () => {
      const { router } = draw(ADMIN);
      expect(title()).toHaveTextContent('Notifications');
      expect(row('Notifications')).toHaveAttribute('aria-current', 'page');
      const { key } = router.state.location;
      fireEvent.click(row('Notifications'));
      expect(router.state.location.key).toBe(key);

      await press('Telegram');
      expect(title()).toHaveFocus();
      expect(list()).toBeInTheDocument();
      expect(row('Telegram')).toHaveAttribute('aria-current', 'page');
      expect(row('Notifications')).not.toHaveAttribute('aria-current');
      await press('People');
      await back(router);
      expect(title()).toHaveTextContent('Telegram');
      await back(router);
      expect(title()).toHaveTextContent('Notifications');
    });

    it('keeps the page, and the list where it was, when the window becomes a phone’s', async () => {
      const width = switchableMatchMedia(false);
      vi.stubGlobal('matchMedia', width.matchMedia);
      draw(MEMBER);
      await press('Shared links');
      const panel = screen.getByText('Links panel');
      act(() => {
        width.set(true);
      });
      expect(list()).toBeNull();
      expect(screen.getByText('Links panel')).toBe(panel);
      act(() => {
        width.set(false);
      });
      expect(list()).toBeInTheDocument();
      expect(screen.getByText('Links panel')).toBe(panel);
    });
  });

  it.each([
    ['Mail and calendar', ['Mail panel']],
    ["Aura's permissions", ['Approvals panel']],
    ['Shared links', ['Links panel']],
    ['Security', ['Security panel']],
    ['Models', ['Models panel']],
    ['Spending and limits', ['Spend panel']],
    ['People', ['Roster panel']],
    ['Telegram', ['Telegram panel', 'Telegram accounts panel']],
    ['Remote access', ['Remote access panel']],
    [
      'Services',
      ['Settings of backends without AURA_STT_CLOUD_MODEL,AURA_TTS_MODEL,AURA_TTS_CLOUD_VOICE'],
    ],
  ])('holds in %s the panels %j, and no other', async (name, panels) => {
    draw(ADMIN);
    await press(name);
    expect(screen.getAllByText(/panel$|^Settings of/).map((panel) => panel.textContent)).toEqual(
      panels,
    );
  });

  it('opens the wizard for a new person from People', async () => {
    const onCreateIdentity = vi.fn();
    draw(ADMIN, { onCreateIdentity });
    await press('People');
    fireEvent.click(screen.getByRole('button', { name: 'Create identity' }));
    expect(onCreateIdentity).toHaveBeenCalledOnce();
  });

  it('brings Security back once a failed config read succeeds', async () => {
    const { client, unmount } = draw(MEMBER, { config: 502 });
    await waitFor(() => {
      expect(client.getQueryState(['auth', 'config'])?.status).toBe('success');
    });
    expect(screen.queryByRole('button', { name: 'Security' })).toBeNull();
    unmount();

    // A minute later the null answer is stale, so the next visit reads the config again.
    const later = Date.now() + 61_000;
    vi.spyOn(Date, 'now').mockReturnValue(later);
    draw(MEMBER, { client });
    expect(await screen.findByRole('button', { name: 'Security' })).toBeInTheDocument();
  });

  it('keeps the ChatGPT account in the profile for a member, not for an admin', async () => {
    const member = draw(MEMBER, { entry: at('profile') });
    expect(
      await screen.findByRole('heading', { name: 'Your ChatGPT account' }),
    ).toBeInTheDocument();
    member.unmount();
    draw(ADMIN, { entry: at('profile') });
    expect(await screen.findByDisplayValue('Ada')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Your ChatGPT account' })).toBeNull();
  });

  // jsdom is not a secure page, so the page says what the address lacks.
  it('goes from Notifications to remote access for an admin, and offers a member no way', async () => {
    const name = 'Notifications on this device';
    const member = draw(MEMBER);
    const region = await screen.findByRole('region', { name });
    expect(within(region).getByText(/remote access address/)).toBeInTheDocument();
    expect(within(region).queryByRole('button')).toBeNull();
    member.unmount();

    const { asked } = draw(ADMIN);
    const own = await screen.findByRole('region', { name });
    fireEvent.click(await within(own).findByRole('button', { name: 'Remote access' }));
    expect(await screen.findByText('Remote access panel')).toBeInTheDocument();
    expect(asked).toContain('GET /api/settings/remote-access');
  });

  it.each(['model', 'budget', 'backends'])(
    'shows a member the list for the admin page %s, and asks nothing of an admin',
    async (id) => {
      const { asked } = draw(MEMBER, { entry: at(id) });
      expect(title()).toHaveTextContent('Notifications');
      expect(screen.queryByText(/^Models panel$|^Spend panel$|^Settings of/)).toBeNull();
      await screen.findByRole('switch', { name: 'Do not disturb' });
      expect(
        asked.filter((path) => /\/api\/(settings($|\/llm|\/remote)|admin)/.test(path)),
      ).toEqual([]);
    },
  );
});
