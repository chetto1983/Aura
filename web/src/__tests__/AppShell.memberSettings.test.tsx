import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { AppShell } from '../AppShell';
import '../i18n/i18n';
import { fetchOnboardingStatus } from '../onboarding/onboardingApi';
import { PHONE_QUERY } from '../shell/breakpoints';
import { switchableMatchMedia } from '../test/mediaQuery';
import { servePhone } from '../test/settingsServer';

// A member in the real shell and the real Settings workspace (spec A1, 2026-11-20): Settings is
// theirs to open, the list carries only the pages of their own, and no deep link reaches an admin
// page. The member holds governance.write like every identity, but not identity.create, which is
// what makes an administrator in the cockpit.

vi.mock('../activity/ActivityPanel', () => import('@/test/activityPanelStub'));
// The cockpit starts on the chat, whose chunk held the thread for longer than this suite waits
// (measured 2026-12-23: over 30 s on a busy pool). Nothing here reads it.
vi.mock('../chat/ExternalStoreChat', () => ({ ExternalStoreChat: () => null }));

vi.mock('../onboarding/onboardingApi', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../onboarding/onboardingApi')>();
  return { ...actual, fetchOnboardingStatus: vi.fn() };
});

// identity.userSet: what a provisioned member is granted.
const MEMBER_CAPABILITIES = ['agent.run', 'governance.read', 'governance.write', 'share.public'];

const ROUTES: Record<string, unknown> = {
  '/api/me': { identity_id: 'member', capabilities: MEMBER_CAPABILITIES },
  '/api/conversations': [],
  '/api/profile': {},
  '/api/settings/chatgpt/status': {
    connected: false,
    email: '',
    plan_enabled: false,
    status: 'disconnected',
  },
};

function stubServer(more: Record<string, unknown> = {}): string[] {
  const paths: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = new URL(input instanceof Request ? input.url : String(input), 'http://cockpit');
      paths.push(url.pathname);
      const body = more[url.pathname] ??
        ROUTES[url.pathname] ?? { ok: true, ready: true, deps: {} };
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
    }),
  );
  return paths;
}

function renderShellAt(entry: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const router = createMemoryRouter([{ path: '/*', element: <AppShell /> }], {
    initialEntries: [entry],
  });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

// Settings is a lazy chunk; its first import under a busy worker pool outlasts findBy's default 1 s.
const LAZY = { timeout: 8_000 };

const ROWS = [
  'Notifications',
  'Appearance and language',
  'Your profile',
  'Mail and calendar',
  "Aura's permissions",
  'Shared links',
  'Spending and limits',
];

/** The header's button is there too, as is the drawer's: the list is the navigation named so. */
const findList = () => screen.findByRole('navigation', { name: 'Settings' }, LAZY);

function rows(list: HTMLElement): (string | null | undefined)[] {
  return within(list)
    .getAllByRole('button')
    .map((row) => row.querySelector('[data-slot=item-title]')?.textContent);
}

describe('AppShell — a member in Settings', { timeout: 15_000 }, () => {
  beforeEach(() => {
    localStorage.clear();
    vi.mocked(fetchOnboardingStatus).mockReset();
    vi.mocked(fetchOnboardingStatus).mockResolvedValue({
      required: false,
      completed: true,
      skipped: false,
      routeRequired: false,
    });
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('AMemberOpensSettingsAndSeesOnlyTheirOwnPages', async () => {
    const paths = stubServer();
    renderShellAt('/');
    const nav = await screen.findByRole('navigation', { name: 'Primary' });
    await waitFor(() => {
      expect(paths).toContain('/api/me');
    });

    fireEvent.click(await within(nav).findByRole('button', { name: 'Settings' }));

    const list = await findList();
    expect(rows(list)).toEqual(ROWS);
    expect(within(nav).queryByRole('button', { name: 'Tools' })).toBeNull();
    fireEvent.click(within(list).getByRole('button', { name: 'Your profile' }));
    expect(await screen.findByRole('heading', { name: 'Your ChatGPT account' })).toBeTruthy();
    expect(paths).not.toContain('/api/settings');
  });

  it('AMemberFollowsTheSettingsMailLink', async () => {
    const paths = stubServer();
    const router = renderShellAt('/?settings=mail');

    expect(
      await screen.findByRole('heading', { name: 'Mail and calendar', level: 1 }, LAZY),
    ).toBeTruthy();
    expect(
      screen.getByRole('button', { name: 'Mail and calendar' }).getAttribute('aria-current'),
    ).toBe('page');
    expect(screen.getByRole('link', { name: 'Manage accounts in Mail' }).getAttribute('href')).toBe(
      '/mail/settings/accounts',
    );
    await waitFor(() => {
      expect(router.state.location.search).toBe('');
    });
    expect(screen.queryByText(/Provider OAuth apps/)).toBeNull();
    expect(paths).not.toContain('/api/mail/provider-apps');
  });

  it('opens a member’s own spending on a link to it', async () => {
    stubServer();
    // A link met once it is known who is reading, as from a notification on an open cockpit.
    const router = renderShellAt('/?settings=profile');
    await screen.findByRole('heading', { name: 'Your profile', level: 1 }, LAZY);
    await findList();
    await act(() => router.navigate('/?settings=budget'));

    expect(
      await screen.findByRole('heading', { name: 'Spending and limits', level: 1 }, LAZY),
    ).toBeTruthy();
    expect(
      screen.getByRole('button', { name: 'Spending and limits' }).getAttribute('aria-current'),
    ).toBe('page');
  });

  it('opens the notifications on an old link to the page of the mail alerts', async () => {
    const paths = stubServer();
    const router = renderShellAt('/?settings=mail-alerts');
    expect(
      await screen.findByRole('heading', { name: 'Notifications', level: 1 }, LAZY),
    ).toBeTruthy();
    await waitFor(() => {
      expect(router.state.location.search).toBe('');
    });
    expect(screen.queryByText('Important mail')).toBeNull();
    expect(paths).not.toContain('/api/mail-alert');
  });

  it('lands a member who follows a link to an admin page on their notifications', async () => {
    stubServer();
    renderShellAt('/?settings=backends');

    const list = await findList();
    expect(rows(list)).toEqual(ROWS);
    expect(
      within(list).getByRole('button', { name: 'Notifications' }).getAttribute('aria-current'),
    ).toBe('page');
    expect(screen.queryByRole('heading', { name: 'Sidecar and cloud backends' })).toBeNull();
  });

  it('keeps the text typed in the profile when the window crosses the phone’s width', async () => {
    const width = switchableMatchMedia(false, PHONE_QUERY);
    vi.stubGlobal('matchMedia', width.matchMedia);
    stubServer();
    renderShellAt('/?settings=profile');
    const name = () => screen.getByLabelText<HTMLInputElement>('Name');
    await screen.findByLabelText('Name', {}, LAZY);
    fireEvent.change(name(), { target: { value: 'Bea' } });
    for (const phone of [true, false]) {
      act(() => {
        width.set(phone);
      });
      expect(name().value).toBe('Bea');
      expect(screen.getByRole('region', { name: 'Your profile' })).toContainElement(name());
    }
  });

  describe('on a phone', () => {
    const titles = () => screen.getAllByRole('heading', { level: 1 }).map((h) => h.textContent);

    beforeEach(() => {
      servePhone(true);
    });

    it('has one title and the way back in the bar, on the page as on the list', async () => {
      stubServer();
      renderShellAt('/?settings=permissions');
      const page = await screen.findByRole('region', { name: "Aura's permissions" }, LAZY);
      expect(page).toBeTruthy();
      expect(titles()).toEqual(["Aura's permissions"]);
      expect(screen.queryByRole('button', { name: 'Menu' })).toBeNull();

      fireEvent.click(screen.getByRole('button', { name: 'Back' }));
      const list = await findList();
      expect(titles()).toEqual(['Settings']);
      expect(screen.getByRole('button', { name: 'Menu' })).toBeTruthy();
      fireEvent.click(within(list).getByRole('button', { name: 'Shared links' }));
      await waitFor(() => {
        expect(titles()).toEqual(['Shared links']);
      });
      expect(document.activeElement?.getAttribute('aria-label')).toBe('Shared links');
    });

    it('follows a link to Security when the last page was Documents', async () => {
      sessionStorage.setItem('aura.shell.surface', 'documents');
      stubServer({ '/api/auth/config': { provider: 'authula' } });
      const router = renderShellAt('/?settings=security');
      await waitFor(() => {
        expect(titles()).toEqual(['Security']);
      }, LAZY);
      expect(router.state.location.pathname).toBe('/');
    });

    async function chooseSettingsInTheDrawer() {
      const drawer = await screen.findByRole('dialog', { name: 'Aura' });
      fireEvent.click(within(drawer).getByRole('button', { name: 'More' }));
      const more = await screen.findByRole('dialog', { name: 'More' });
      fireEvent.click(within(more).getByRole('button', { name: 'Settings' }));
    }

    // A page's bar has the arrow where the menu button was: the drawer is swiped in from the edge.
    it('shows the list when Settings is chosen again from the drawer on a page', async () => {
      stubServer();
      const router = renderShellAt('/');
      fireEvent.click(await screen.findByRole('button', { name: 'Menu' }));
      await chooseSettingsInTheDrawer();
      fireEvent.click(within(await findList()).getByRole('button', { name: "Aura's permissions" }));
      await screen.findByRole('region', { name: "Aura's permissions" });
      const shell = document.querySelector('.aura-shell');
      if (shell === null) throw new Error('no shell');
      fireEvent.touchStart(shell, { touches: [{ clientX: 1, clientY: 100 }] });
      fireEvent.touchMove(shell, { touches: [{ clientX: 300, clientY: 100 }] });
      fireEvent.touchEnd(shell, { changedTouches: [{ clientX: 300, clientY: 100 }] });
      await chooseSettingsInTheDrawer();

      expect(await findList()).toBeInTheDocument();
      expect(titles()).toEqual(['Settings']);
      expect(screen.queryByRole('dialog')).toBeNull();
      expect(screen.queryByRole('button', { name: 'Back' })).toBeNull();
      expect(screen.getByRole('button', { name: 'Menu' })).toBeTruthy();
      // One Back leaves the settings: the list was gone back to, not added again.
      await act(() => router.navigate(-1));
      expect(shell.getAttribute('data-surface')).toBe('chat');
    });

    it.each([
      ['authula', 'Security', { surface: 'settings', page: 'security', pageUnder: true }],
      ['tailscale', 'Settings', { surface: 'settings' }],
    ])('follows a link to Security once it knows of %s', async (provider, title, state) => {
      stubServer({ '/api/auth/config': { provider } });
      const router = renderShellAt('/?settings=security');
      await waitFor(() => {
        expect(router.state.location.state).toEqual(state);
      });
      await waitFor(() => {
        expect(titles()).toEqual([title]);
      });
      expect(router.state.location.search).toBe('');
      expect(router.state.historyAction).toBe(provider === 'authula' ? 'PUSH' : 'REPLACE');
    });
  });
});
