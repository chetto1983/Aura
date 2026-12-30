import { StrictMode } from 'react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createBrowserRouter, createMemoryRouter, NavigationType, useLocation } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { MODES, type SurfaceIntent } from '../../shell/modes';
import { useRoutedSurface } from '../../shell/useRoutedSurface';
import { servePhone } from '../../test/settingsServer';
import { SETTINGS_AREA, SETTINGS_PAGES, type SettingsPageId } from '../settingsSections';
import { useAreaBar, useAreaChoice } from '../../shell/area/areaShell';
import { useAreaPage } from '../../shell/area/useAreaPage';
import { useSettingsLink } from '../settingsShell';
import { useSettingsPages } from '../useSettingsPage';

// The shell and the settings over a real router: the page, the bar's title and arrow, the one-shot
// link and what the shell's navigation does, all read from the history.

const caller = vi.hoisted(() => ({ isAdmin: true, answered: true, authula: true }));
vi.mock('../../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: caller.isAdmin, answered: caller.answered }),
}));
vi.mock('../securityApi', () => ({
  useAuthulaProvider: (enabled: boolean) => enabled && caller.authula,
  useAuthulaAnswer: (enabled: boolean) => (enabled ? caller.authula : undefined),
}));

function Cockpit({ onLink }: { readonly onLink: () => void }) {
  const { surface, setSurface: goTo, showAddress } = useRoutedSurface(MODES);
  const setSurface = useAreaChoice(surface, goTo);
  useSettingsLink(onLink);
  const { page, open, back } = useAreaPage(SETTINGS_AREA, useSettingsPages(true));
  const bar = useAreaBar(surface);
  const location = useLocation();
  return (
    <>
      <output>{`${surface}/${page ?? 'list'}`}</output>
      <h1>{bar.title}</h1>
      <p data-testid="where">{location.pathname + location.search}</p>
      {bar.onBack === undefined ? null : <button onClick={bar.onBack}>arrow</button>}
      <button onClick={back}>back</button>
      {(['chat', 'settings', 'board', 'documents'] as SurfaceIntent[]).map((mode) => (
        <button
          key={mode}
          onClick={() => {
            setSurface(mode);
          }}
        >
          {`go ${mode}`}
        </button>
      ))}
      <button
        onClick={() => {
          setSurface(surface, '/', { replace: true });
        }}
      >
        clean the address
      </button>
      <button
        onClick={() => {
          showAddress('/', { replace: true });
        }}
      >
        conversation deleted
      </button>
      <button
        onClick={() => {
          showAddress('/c/new');
        }}
      >
        conversation made
      </button>
      {SETTINGS_PAGES.map(({ id }) => (
        <button
          key={id}
          onClick={() => {
            open(id);
          }}
        >
          {id}
        </button>
      ))}
    </>
  );
}

type Entry = string | { readonly pathname: string; readonly state?: unknown };
const CHAT = { pathname: '/', state: { surface: 'chat' } };
const SETTINGS = { pathname: '/', state: { surface: 'settings' } };
const at = (page: string, under = false) => ({
  pathname: '/',
  state: { surface: 'settings', page, ...(under ? { pageUnder: true } : {}) },
});

async function cockpit(entries: Entry[], { strict = false } = {}) {
  const router = createMemoryRouter([{ path: '*', element: <Cockpit onLink={onLink} /> }], {
    initialEntries: entries,
    initialIndex: entries.length - 1,
  });
  const moves: NavigationType[] = [];
  let seen = router.state.location.key;
  router.subscribe(({ location, historyAction, navigation }) => {
    if (navigation.state !== 'idle' || location.key === seen) return;
    seen = location.key;
    moves.push(historyAction);
  });
  const app = (
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  );
  render(strict ? <StrictMode>{app}</StrictMode> : app);
  await settle();
  const pushes = () => moves.filter((move) => move === NavigationType.Push).length;
  return { router, pushes };
}

const onLink = vi.fn();
const settle = () =>
  act(async () => {
    for (let turn = 0; turn < 20; turn += 1) await Promise.resolve();
  });
const shown = () => document.querySelector('output')?.textContent;
const title = () => screen.getByRole('heading').textContent;
const arrow = () => screen.queryByRole('button', { name: 'arrow' });
const button = (name: string) => screen.getByRole('button', { name });

async function tap(name: string) {
  fireEvent.click(button(name));
  await settle();
}
async function go(router: Awaited<ReturnType<typeof cockpit>>['router'], delta: number) {
  await act(() => router.navigate(delta));
  await settle();
}

describe('the page of the settings', () => {
  beforeEach(() => {
    localStorage.clear();
    onLink.mockClear();
    Object.assign(caller, { isAdmin: true, answered: true, authula: true });
    servePhone(true);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('opens a page in one entry, and goes back to the list in the history', async () => {
    const { router, pushes } = await cockpit([CHAT, SETTINGS]);
    expect(shown()).toBe('settings/list');
    expect(title()).toBe('Settings');
    expect(arrow()).toBeNull();

    await tap('profile');
    expect(shown()).toBe('settings/profile');
    expect(title()).toBe('Your profile');
    expect(pushes()).toBe(1);

    await tap('arrow');
    expect(shown()).toBe('settings/list');
    // The arrow added nothing: Back leaves the settings.
    await go(router, -1);
    expect(shown()).toBe('chat/list');
    await go(router, 2);
    expect(shown()).toBe('settings/profile');
  });

  it('goes back through a page of a page', async () => {
    const { router } = await cockpit([CHAT, SETTINGS]);
    await tap('notifications');
    await tap('reminders');
    expect(title()).toBe('Reminders, results and followed mails');
    await tap('arrow');
    expect(shown()).toBe('settings/notifications');
    await tap('arrow');
    expect(shown()).toBe('settings/list');
    await go(router, -1);
    expect(shown()).toBe('chat/list');
  });

  it.each([
    ['profile', 'settings/list'],
    ['reminders', 'settings/notifications'],
  ])('takes the arrow of a lone %s to its parent, never out of the settings', async (id, to) => {
    const { router, pushes } = await cockpit([CHAT, at(id)]);
    await tap('arrow');
    expect(shown()).toBe(to);
    expect(pushes()).toBe(0);
    await go(router, -1);
    expect(shown()).toBe('chat/list');
  });

  it('says nothing is under a page opened from another topic, as on a desktop', async () => {
    servePhone(false);
    await cockpit([SETTINGS]);
    await tap('profile');
    await tap('mail');
    await tap('arrow');
    expect(shown()).toBe('settings/list');
  });

  it('takes two quick presses of the arrow for one', async () => {
    await cockpit([CHAT, SETTINGS, at('profile', true)]);
    const pressed = button('arrow');
    act(() => {
      pressed.click();
      pressed.click();
    });
    await settle();
    expect(shown()).toBe('settings/list');
  });

  it('adds nothing for the page already open', async () => {
    const { pushes } = await cockpit([SETTINGS]);
    await tap('profile');
    await tap('profile');
    expect(pushes()).toBe(1);
  });

  it('keeps the page through a reload, and through Back from another surface', async () => {
    const { router } = await cockpit([at('profile', true)], { strict: true });
    expect(shown()).toBe('settings/profile');
    await tap('go board');
    expect(shown()).toBe('board/list');
    expect(router.state.location.state).toEqual({ surface: 'board' });
    await go(router, -1);
    expect(shown()).toBe('settings/profile');
  });

  it.each(['board', 'documents'])('starts from the list again after %s', async (elsewhere) => {
    await cockpit([SETTINGS]);
    await tap('profile');
    await tap(`go ${elsewhere}`);
    await tap('go settings');
    expect(shown()).toBe('settings/list');
  });

  it('keeps the page when only the address changes under it', async () => {
    const { router } = await cockpit([SETTINGS]);
    await tap('profile');
    await tap('clean the address');
    expect(shown()).toBe('settings/profile');
    await tap('conversation deleted');
    expect(shown()).toBe('settings/profile');
    await tap('conversation made');
    expect(screen.getByTestId('where')).toHaveTextContent('/c/new');
    expect(shown()).toBe('settings/profile');
    // The entry below is the page again, so the arrow may not go through it.
    await tap('arrow');
    expect(shown()).toBe('settings/list');
    await go(router, -1);
    expect(shown()).toBe('settings/profile');
  });

  it('drops a topic from an entry that names no surface', async () => {
    sessionStorage.setItem('aura.shell.surface', 'board');
    const { router } = await cockpit([{ pathname: '/', state: { page: 'profile' } }]);
    expect(router.state.location.state).toEqual({ surface: 'board' });
  });

  it.each([
    ['an admin page', 'model', { isAdmin: false }],
    ['Security without Authula', 'security', { authula: false }],
    ['a page nobody has', 'nowhere', {}],
  ])('reads %s as the list', async (_case, id, who) => {
    Object.assign(caller, who);
    const { router } = await cockpit([at(id)]);
    expect(shown()).toBe('settings/list');
    expect(title()).toBe('Settings');
    expect(arrow()).toBeNull();
    // Read, not rewritten: an answer that comes later may still open it.
    expect(router.state.location.state).toMatchObject({ page: id });
  });

  describe('chosen again in the shell', () => {
    it.each([
      ['with the list under it', at('profile', true)],
      ['alone', at('profile')],
    ])('goes to the list on a phone from a page %s', async (_case, entry) => {
      const { router } = await cockpit(
        [CHAT, SETTINGS, entry].slice(entry.state.pageUnder ? 0 : -1),
      );
      await tap('go settings');
      expect(shown()).toBe('settings/list');
      expect(router.state.location.state).toEqual({ surface: 'settings' });
    });

    it('goes to the list from a page of a page too', async () => {
      await cockpit([SETTINGS]);
      await tap('notifications');
      await tap('reminders');
      await tap('go settings');
      expect(shown()).toBe('settings/list');
    });

    it('moves nothing on a desktop', async () => {
      servePhone(false);
      const { router } = await cockpit([SETTINGS, at('profile', true)]);
      const { key } = router.state.location;
      await tap('go settings');
      expect(router.state.location.key).toBe(key);
    });
  });

  describe('?settings=', () => {
    const OLD_IDS: SettingsPageId[] = [
      'profile',
      'mail',
      'security',
      'model',
      'budget',
      'backends',
      'identities',
      'channels',
      'sharing',
      'remote-access',
    ];

    it.each([...OLD_IDS, 'notifications', 'appearance', 'permissions'])(
      'opens %s on a phone with the list under it, under StrictMode too',
      async (id) => {
        const { router, pushes } = await cockpit([`/?settings=${id}`], { strict: true });
        expect(shown()).toBe(`settings/${id}`);
        expect(screen.getByTestId('where')).toHaveTextContent(/^\/$/);
        expect(pushes()).toBe(1);
        expect(onLink).toHaveBeenCalledOnce();
        await go(router, -1);
        expect(shown()).toBe('settings/list');
      },
    );

    it('adds one entry to the browser itself, with the list below', async () => {
      window.history.replaceState(null, '', '/?settings=notifications');
      const before = window.history.length;
      const router = createBrowserRouter([{ path: '*', element: <Cockpit onLink={onLink} /> }]);
      render(
        <StrictMode>
          <QueryClientProvider client={new QueryClient()}>
            <RouterProvider router={router} />
          </QueryClientProvider>
        </StrictMode>,
      );
      await waitFor(() => {
        expect(shown()).toBe('settings/notifications');
      });
      expect(window.history.length).toBe(before + 1);
      expect(window.location.search).toBe('');
      fireEvent.click(button('arrow'));
      await waitFor(() => {
        expect(shown()).toBe('settings/list');
      });
      expect(window.history.state).toMatchObject({ usr: { surface: 'settings' } });
      router.dispose();
    });

    it('puts the list and Notifications under a page of Notifications', async () => {
      const { router, pushes } = await cockpit(['/?settings=reminders']);
      expect(shown()).toBe('settings/reminders');
      expect(pushes()).toBe(2);
      await tap('arrow');
      expect(shown()).toBe('settings/notifications');
      await go(router, -1);
      expect(shown()).toBe('settings/list');
    });

    it('opens the notifications for a link to the page that is gone, and the list for an entry kept from before', async () => {
      const { router, pushes } = await cockpit(['/?settings=mail-alerts']);
      expect(shown()).toBe('settings/notifications');
      expect(pushes()).toBe(1);
      await act(() =>
        router.navigate('/', { state: { surface: 'settings', page: 'mail-alerts' } }),
      );
      await settle();
      expect(shown()).toBe('settings/list');
    });

    it('opens the page alone on a desktop, adding nothing', async () => {
      servePhone(false);
      const { router, pushes } = await cockpit(['/?settings=profile'], { strict: true });
      expect(shown()).toBe('settings/profile');
      expect(pushes()).toBe(0);
      expect(router.state.location.state).toEqual({ surface: 'settings', page: 'profile' });
    });

    it('follows a second link in the same session', async () => {
      const { router } = await cockpit(['/?settings=profile']);
      await act(() => router.navigate('/?settings=mail', { state: { surface: 'chat' } }));
      await settle();
      expect(shown()).toBe('settings/mail');
      await go(router, -2);
      expect(shown()).toBe('settings/profile');
    });

    it('opens nothing for an id nobody has, and leaves the address clean', async () => {
      sessionStorage.setItem('aura.shell.surface', 'board');
      const { pushes } = await cockpit(['/c/abc?settings=nowhere&x=1'], { strict: true });
      expect(shown()).toBe('chat/list');
      expect(screen.getByTestId('where')).toHaveTextContent(/^\/c\/abc\?x=1$/);
      expect(pushes()).toBe(0);
      expect(onLink).not.toHaveBeenCalled();
    });

    it.each([
      ['a member who follows an admin link', 'model', { isAdmin: false }],
      ['whoever follows Security without Authula', 'security', { authula: false }],
    ])('shows %s the list, once', async (_case, id, who) => {
      Object.assign(caller, who);
      const { router, pushes } = await cockpit([`/?settings=${id}`]);
      expect(router.state.location.state).toEqual({ surface: 'settings' });
      expect(shown()).toBe('settings/list');
      expect(pushes()).toBe(0);
    });
  });
});
