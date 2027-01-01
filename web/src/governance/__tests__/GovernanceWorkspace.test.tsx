import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import '../../i18n/i18n';
import { resources } from '../../i18n/resources';
import { PHONE_QUERY } from '../../shell/breakpoints';
import { switchableMatchMedia } from '../../test/mediaQuery';
import { servePhone } from '../../test/settingsServer';
import { TOOLS_PAGES } from '../toolsPages';

// Strumenti: the list of its five pages and one board per page. The boards are stubbed, their data
// hooks have their own tests.

const caller = vi.hoisted(() => ({ isAdmin: true }));
vi.mock('../../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: caller.isAdmin, answered: true }),
}));
vi.mock('../connectors/ConnectorsPage', () => ({
  ConnectorsPage: () => <div data-testid="board">mcp</div>,
}));
vi.mock('../connectors/ConnectorPage', () => ({
  ConnectorPage: ({ name }: { name: string }) => <div data-testid="board">{`mcp ${name}`}</div>,
}));
vi.mock('../SkillsBoard', () => ({
  SkillsBoard: () => <div data-testid="board">skills</div>,
}));
vi.mock('../PluginsBoard', () => ({
  PluginsBoard: ({ onOpenServer }: { onOpenServer: (name: string) => void }) => (
    <div data-testid="board">
      plugins
      <button
        type="button"
        onClick={() => {
          onOpenServer('broker-cloud');
        }}
      >
        open broker-cloud
      </button>
    </div>
  ),
}));
vi.mock('../SchedulerBoard', () => ({
  SchedulerBoard: () => <div data-testid="board">scheduler</div>,
}));
vi.mock('../../audit/AdminAuditView', () => ({
  AdminAuditView: () => <div data-testid="board">audit</div>,
}));

const { default: GovernanceWorkspace } = await import('../GovernanceWorkspace');

const NAMES = ['Connectors', 'Skills', 'Packages', 'Scheduled tasks', 'Activity log'];
const BOARDS = [
  ['mcp', 'Connectors'],
  ['skills', 'Skills'],
  ['plugins', 'Packages'],
  ['scheduler', 'Scheduled tasks'],
  ['audit', 'Activity log'],
] as const;

function draw(state: object = { surface: 'governance' }) {
  const router = createMemoryRouter([{ path: '*', element: <GovernanceWorkspace /> }], {
    initialEntries: [{ pathname: '/', state }],
  });
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return router;
}

const list = () => screen.queryByRole('navigation', { name: 'Tools' });
const theList = () => screen.getByRole('navigation', { name: 'Tools' });
const row = (name: string) => within(theList()).getByRole('button', { name });
const board = async () => (await screen.findByTestId('board')).textContent;

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('Strumenti on a phone', () => {
  beforeEach(() => {
    servePhone(true);
  });

  it('shows five rows and one page at a time', async () => {
    const router = draw();
    expect(within(theList()).getAllByRole('button')).toHaveLength(5);
    for (const name of NAMES) expect(row(name)).toBeTruthy();
    expect(screen.queryByTestId('board')).toBeNull();

    fireEvent.click(row('Skills'));
    expect(await board()).toBe('skills');
    expect(list()).toBeNull();
    expect(screen.getByRole('region', { name: 'Skills' })).toHaveFocus();

    await act(() => router.navigate(-1));
    expect(row('Skills')).toHaveFocus();
    expect(screen.queryByTestId('board')).toBeNull();
  });

  it.each(BOARDS)('mounts the %s board whole, on its page', async (id, name) => {
    draw();
    fireEvent.click(row(name));
    expect(await screen.findAllByTestId('board')).toHaveLength(1);
    expect(screen.getByTestId('board').textContent).toContain(id);
  });

  it('opens a package’s connector on the connectors’ page', async () => {
    const router = draw();
    fireEvent.click(row('Packages'));
    fireEvent.click(await screen.findByRole('button', { name: 'open broker-cloud' }));
    expect(await screen.findByText('mcp broker-cloud')).toBeTruthy();
    expect(router.state.location.state).toEqual({
      surface: 'governance',
      page: 'mcp/broker-cloud',
    });
    await act(() => router.navigate(-1));
    expect(await screen.findByRole('button', { name: 'open broker-cloud' })).toBeTruthy();
  });
});

describe('Strumenti on a desktop', () => {
  beforeEach(() => {
    servePhone(false);
  });

  it('shows the list beside the page, opened on the connectors', async () => {
    draw();
    expect(await board()).toBe('mcp');
    expect(row('Connectors').getAttribute('aria-current')).toBe('page');
    // The connectors' pages are headed as the settings' are.
    expect(screen.getByRole('heading', { level: 1, name: 'Connectors' }).className).not.toContain(
      'sr-only',
    );
    fireEvent.click(row('Activity log'));
    expect(await screen.findByText('audit')).toBeTruthy();
    // A board draws what is seen: its name is there for the focus and a screen reader.
    expect(screen.getByRole('heading', { level: 1, name: 'Activity log' }).className).toContain(
      'sr-only',
    );
    expect(screen.getByTestId('board').closest('.overflow-y-auto')).not.toBeNull();
    expect(screen.getAllByTestId('board')).toHaveLength(1);
  });

  it('keeps the connectors’ row current on the page of one', async () => {
    draw({ surface: 'governance', page: 'mcp/mail' });
    expect(await board()).toBe('mcp mail');
    expect(row('Connectors').getAttribute('aria-current')).toBe('page');
    fireEvent.click(row('Connectors'));
    expect(await board()).toBe('mcp');
  });
});

describe('Strumenti for a member', () => {
  beforeEach(() => {
    caller.isAdmin = false;
    servePhone(true);
  });
  afterEach(() => {
    caller.isAdmin = true;
  });

  it('has every page but the activity log', () => {
    draw();
    const names = within(theList())
      .getAllByRole('button')
      .map((button) => button.textContent);
    expect(names).toEqual(NAMES.slice(0, 4));
  });

  it('reads the page that adds a connector as the connectors’ list', async () => {
    draw({ surface: 'governance', page: 'mcp/+' });
    expect(await board()).toBe('mcp');
  });
});

describe('the way back from a row on a desktop', () => {
  it('gives the focus to the row, from the page opened with none named', async () => {
    servePhone(false);
    const router = draw();
    fireEvent.click(row('Skills'));
    expect(await screen.findByText('skills')).toBeTruthy();
    await act(() => router.navigate(-1));
    expect(row('Skills')).toHaveFocus();
  });
});

describe('Strumenti on a turned phone', () => {
  it('keeps the board mounted from one column to two and back', async () => {
    const width = switchableMatchMedia(true, PHONE_QUERY);
    vi.stubGlobal('matchMedia', width.matchMedia);
    draw({ surface: 'governance', page: 'skills' });
    const mounted = await screen.findByTestId('board');
    act(() => {
      width.set(false);
    });
    expect(list()).not.toBeNull();
    expect(screen.getByTestId('board')).toBe(mounted);
    act(() => {
      width.set(true);
    });
    expect(list()).toBeNull();
    expect(screen.getByTestId('board')).toBe(mounted);
  });
});

describe('the names of Strumenti', () => {
  it('are those of the approved copy, in both languages', () => {
    const { en, it: italian } = resources;
    const named = (names: Record<string, string>) => TOOLS_PAGES.map(({ id }) => names[id]);
    expect(named(en.translation.governance.sections)).toEqual(NAMES);
    expect(named(italian.translation.governance.sections)).toEqual([
      'Connettori',
      'Competenze',
      'Pacchetti',
      'Attività programmate',
      'Registro',
    ]);
    expect(en.translation.shell.modes.governance).toBe('Tools');
    expect(italian.translation.shell.modes.governance).toBe('Strumenti');
  });
});
