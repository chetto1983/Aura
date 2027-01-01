import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, NavigationType } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { StrictMode } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../../../i18n/i18n';
import { TOOLS_AREA, useToolsPages } from '../../../governance/toolsPages';
import { SETTINGS_AREA } from '../../../settings/settingsSections';
import { useSettingsPages } from '../../../settings/useSettingsPage';
import { servePhone } from '../../../test/settingsServer';
import { MODES, type SurfaceIntent, visibleModes } from '../../modes';
import { useRoutedSurface } from '../../useRoutedSurface';
import type { Area, AreaPage } from '../areaPages';
import { useAreaBar, useAreaChoice, useOpenAreaPage } from '../areaShell';
import { useAreaPage } from '../useAreaPage';

// The shell and either area over a real router: what a history entry says, the bar's title and
// arrow, and what the shell's navigation does.

const caller = vi.hoisted(() => ({ isAdmin: true }));
vi.mock('../../../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: caller.isAdmin, answered: true }),
}));
vi.mock('../../../settings/securityApi', () => ({
  useAuthulaProvider: (enabled: boolean) => enabled,
  useAuthulaAnswer: () => true,
}));

interface Case {
  readonly area: Area<string>;
  readonly name: string;
  /** Two pages of the list, and a page opened from the first. */
  readonly first: string;
  readonly second: string;
  readonly child: string;
  readonly childItem: string | undefined;
  readonly full: string;
}

const SETTINGS_CASE: Case = {
  area: SETTINGS_AREA,
  name: 'Settings',
  first: 'notifications',
  second: 'profile',
  child: 'reminders',
  childItem: undefined,
  full: 'reminders',
};

const TOOLS_CASE: Case = {
  area: TOOLS_AREA,
  name: 'Tools',
  first: 'mcp',
  second: 'skills',
  child: 'mcp',
  childItem: 'mail',
  full: 'mcp/mail',
};

function useVisible(area: Area<string>): readonly AreaPage<string>[] {
  const settings = useSettingsPages(area === SETTINGS_AREA);
  const tools = useToolsPages();
  return area === SETTINGS_AREA ? settings : tools;
}

function Cockpit({ of }: { readonly of: Case }) {
  const modes = visibleModes(MODES);
  const { surface, setSurface: goTo, showAddress } = useRoutedSurface(modes);
  const setSurface = useAreaChoice(surface, goTo);
  const openFromOutside = useOpenAreaPage(goTo);
  const { page, item, open, back } = useAreaPage(of.area, useVisible(of.area));
  const bar = useAreaBar(surface);
  const id = page === undefined ? 'list' : item === undefined ? page : `${page}/${item}`;
  const press = (label: string, run: () => void) => (
    <button type="button" onClick={run}>
      {label}
    </button>
  );
  return (
    <>
      <output>{`${surface}/${id}`}</output>
      <h1>{bar.title}</h1>
      {bar.onBack === undefined ? null : press('arrow', bar.onBack)}
      {press('first', () => {
        open(of.first);
      })}
      {press('second', () => {
        open(of.second);
      })}
      {press('child', () => {
        open(of.child, of.childItem);
      })}
      {press('outside', () => {
        openFromOutside(of.area.surface, of.child, of.childItem);
      })}
      {press('back', back)}
      {press('new address', () => {
        showAddress('/c/new');
      })}
      {(['chat', 'board', 'settings', 'governance'] as SurfaceIntent[]).map((mode) => (
        <button
          type="button"
          key={mode}
          onClick={() => {
            setSurface(mode);
          }}
        >
          {`go ${mode}`}
        </button>
      ))}
    </>
  );
}

const settle = () =>
  act(async () => {
    for (let turn = 0; turn < 20; turn += 1) await Promise.resolve();
  });

async function cockpit(of: Case, states: readonly object[]) {
  const router = createMemoryRouter([{ path: '*', element: <Cockpit of={of} /> }], {
    initialEntries: states.map((state) => ({ pathname: '/', state })),
    initialIndex: states.length - 1,
  });
  let pushed = 0;
  let seen = router.state.location.key;
  router.subscribe(({ location, historyAction, navigation }) => {
    if (navigation.state !== 'idle' || location.key === seen) return;
    seen = location.key;
    if (historyAction === NavigationType.Push) pushed += 1;
  });
  render(
    <StrictMode>
      <QueryClientProvider client={new QueryClient()}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </StrictMode>,
  );
  await settle();
  return { router, pushes: () => pushed };
}

const shown = () => document.querySelector('output')?.textContent;
const title = () => screen.getByRole('heading').textContent;
const arrow = () => screen.queryByRole('button', { name: 'arrow' });
async function tap(name: string) {
  fireEvent.click(screen.getByRole('button', { name }));
  await settle();
}
async function go(router: Awaited<ReturnType<typeof cockpit>>['router'], delta: number) {
  await act(() => router.navigate(delta));
  await settle();
}

describe.each([SETTINGS_CASE, TOOLS_CASE])('a page of $name', (of) => {
  const { surface } = of.area;
  const CHAT = { surface: 'chat' };
  const LIST = { surface };
  const at = (page: string, under = false) => ({
    surface,
    page,
    ...(under ? { pageUnder: true } : {}),
  });

  beforeEach(() => {
    localStorage.clear();
    caller.isAdmin = true;
    servePhone(true);
    let now = 0;
    vi.spyOn(performance, 'now').mockImplementation(() => (now += 1000));
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('opens in one entry, and the arrow goes back in the history', async () => {
    const { router, pushes } = await cockpit(of, [CHAT, LIST]);
    expect(title()).toBe(of.name);
    expect(arrow()).toBeNull();
    await tap('second');
    expect(shown()).toBe(`${surface}/${of.second}`);
    expect(router.state.location.state).toEqual({ surface, page: of.second, pageUnder: true });
    expect(pushes()).toBe(1);
    await tap('second');
    expect(pushes()).toBe(1);
    await tap('arrow');
    expect(shown()).toBe(`${surface}/list`);
    await go(router, -1);
    expect(shown()).toBe('chat/list');
    await go(router, 2);
    expect(shown()).toBe(`${surface}/${of.second}`);
  });

  it('goes back through a page of a page', async () => {
    const { router } = await cockpit(of, [CHAT, LIST]);
    await tap('first');
    await tap('child');
    expect(router.state.location.state).toEqual({ surface, page: of.full, pageUnder: true });
    await tap('arrow');
    expect(shown()).toBe(`${surface}/${of.first}`);
    await tap('arrow');
    expect(shown()).toBe(`${surface}/list`);
  });

  // A desktop draws the first page on the entry of the list: a page of it left behind an entry of
  // its own would make the Back after it do nothing one can see.
  it('leaves nothing behind a page of the page a desktop opens on', async () => {
    servePhone(false);
    const { router, pushes } = await cockpit(of, [CHAT, LIST]);
    await tap('child');
    expect(shown()).toBe(`${surface}/${of.full}`);
    await tap('back');
    expect(router.state.location.state).toEqual(LIST);
    expect(pushes()).toBe(1);
    await go(router, -1);
    expect(shown()).toBe('chat/list');
  });

  it('takes the arrow of a lone page of a page to its parent, adding nothing', async () => {
    const { router, pushes } = await cockpit(of, [CHAT, at(of.full)]);
    expect(shown()).toBe(`${surface}/${of.full}`);
    await tap('arrow');
    expect(shown()).toBe(`${surface}/${of.first}`);
    expect(pushes()).toBe(0);
    await go(router, -1);
    expect(shown()).toBe('chat/list');
  });

  it('takes two quick presses of the arrow for one', async () => {
    vi.spyOn(performance, 'now').mockReturnValue(1000);
    await cockpit(of, [CHAT, LIST, at(of.second, true)]);
    const pressed = screen.getByRole('button', { name: 'arrow' });
    act(() => {
      pressed.click();
      pressed.click();
    });
    await settle();
    expect(shown()).toBe(`${surface}/list`);
  });

  it.each([
    ['a page nobody has', { page: 'nowhere' }],
    ['an item of a page nobody has', { page: 'nowhere/mail' }],
    ['an entry written by the version before', { settings: of.second, settingsUnder: true }],
    ['a page that is not a name', { page: 7 }],
  ])('reads %s as the list', async (_case, keys) => {
    await cockpit(of, [{ surface, ...keys }]);
    expect(shown()).toBe(`${surface}/list`);
    expect(title()).toBe(of.name);
    expect(arrow()).toBeNull();
  });

  it('drops the page when the person leaves the area', async () => {
    const { router } = await cockpit(of, [LIST]);
    await tap('second');
    await tap('go board');
    expect(router.state.location.state).toEqual({ surface: 'board' });
    expect(arrow()).toBeNull();
    await tap(`go ${surface}`);
    expect(shown()).toBe(`${surface}/list`);
  });

  it('keeps the page when only the address changes under it', async () => {
    const { router } = await cockpit(of, [LIST]);
    await tap('second');
    await tap('new address');
    expect(router.state.location.pathname).toBe('/c/new');
    expect(shown()).toBe(`${surface}/${of.second}`);
  });

  it('goes to the list on a phone when the area is chosen again', async () => {
    await cockpit(of, [LIST]);
    await tap('first');
    await tap('child');
    await tap(`go ${surface}`);
    expect(shown()).toBe(`${surface}/list`);
  });

  it('adds nothing for a link to the page already open', async () => {
    const { pushes } = await cockpit(of, [CHAT]);
    await tap('outside');
    await tap('outside');
    expect(pushes()).toBe(1);
  });

  it('opens a page asked for from another surface in one entry', async () => {
    const { router, pushes } = await cockpit(of, [CHAT]);
    await tap('outside');
    expect(shown()).toBe(`${surface}/${of.full}`);
    expect(router.state.location.state).toEqual({ surface, page: of.full });
    expect(pushes()).toBe(1);
    await go(router, -1);
    expect(shown()).toBe('chat/list');
  });
});

describe('a member', () => {
  beforeEach(() => {
    localStorage.clear();
    caller.isAdmin = false;
    servePhone(true);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('opens a page of Tools', async () => {
    await cockpit(TOOLS_CASE, [{ surface: 'governance', page: 'mcp/whatsapp' }]);
    expect(shown()).toBe('governance/mcp/whatsapp');
  });

  it('reads an entry for the activity log as the list', async () => {
    await cockpit(TOOLS_CASE, [{ surface: 'governance', page: 'audit' }]);
    expect(shown()).toBe('governance/list');
  });
});
