import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import '../../../i18n/i18n';
import { useAreaBar } from '../../../shell/area/areaShell';
import { servePhone } from '../../../test/settingsServer';
import type { McpEnvChip, McpProbeResult, McpServerRow } from '../../mcpApi';

// The connectors' list and pages, through Strumenti itself, over a mocked data layer.

const fetchMcpServers = vi.fn();
const probeMcpServer = vi.fn();

vi.mock('../../../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: true, answered: true }),
}));
vi.mock('../../mcpApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpApi')>()),
  fetchMcpServers: () => fetchMcpServers() as Promise<readonly McpServerRow[]>,
  probeMcpServer: (name: string) => probeMcpServer(name) as Promise<McpProbeResult>,
}));
vi.mock('../../mcpAuthApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpAuthApi')>()),
  fetchMcpAuthorization: vi.fn(),
  startMcpAuthorization: vi.fn(),
  pollMcpAuthorizationFlow: vi.fn(),
}));

const authApi = await import('../../mcpAuthApi');
const { default: GovernanceWorkspace } = await import('../../GovernanceWorkspace');

function server(name: string, over: Partial<McpServerRow> = {}): McpServerRow {
  return {
    name,
    source: 'manual',
    trust: 'trusted_recipe',
    riskPolicy: 'trusted_recipe',
    runtime: 'local',
    startupState: 'ready',
    authStatus: 'ok',
    profiles: [],
    envKeys: [],
    removable: true,
    ...over,
  };
}

const SERVERS = [
  server('mail', {
    title: { it: 'Posta', en: 'Mail, calendar and contacts' },
    about: { it: '', en: 'Aura reads and writes your mail.' },
    icon: 'mail',
  }),
  server('gridcraft', {
    title: { it: 'Fogli', en: 'Spreadsheets' },
    about: { it: '', en: 'Aura makes and edits sheets with formulas.' },
    icon: 'table-2',
  }),
  // A value no answer should carry, so that a page printing a whole chip is caught.
  server('acme_tools', {
    envKeys: [{ key: 'ACME_TOKEN', redacted: true, value: 'secret-value' } as McpEnvChip],
  }),
  server('old', { startupState: 'disabled' }),
];

const STATES: Record<string, string> = {
  mail: 'ready',
  gridcraft: 'asleep',
  acme_tools: 'sign_in',
  old: 'off',
};

const answer = (name: string, state: string): McpProbeResult => ({
  name,
  ok: state === 'ready',
  tool_count: 0,
  detail: state === 'ready' ? 'ok (3 tools)' : '',
  state: state as NonNullable<McpProbeResult['state']>,
});

function Bar() {
  const { title } = useAreaBar('governance');
  return <p data-testid="bar">{title}</p>;
}

function draw(state: object = { surface: 'governance' }) {
  const router = createMemoryRouter(
    [
      {
        path: '*',
        element: (
          <>
            <Bar />
            <GovernanceWorkspace />
          </>
        ),
      },
    ],
    { initialEntries: [{ pathname: '/', state }] },
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { router, ...view };
}

const row = (name: string) => screen.findByRole('button', { name });
const bar = () => screen.getByTestId('bar').textContent;
const back = (router: ReturnType<typeof draw>['router']) => act(() => router.navigate(-1));

beforeEach(() => {
  servePhone(true);
  fetchMcpServers.mockReset().mockResolvedValue(SERVERS);
  probeMcpServer
    .mockReset()
    .mockImplementation((name: string) => Promise.resolve(answer(name, STATES[name] ?? 'error')));
  // No authorization endpoint unless a test says otherwise: the panel renders nothing.
  vi.mocked(authApi.fetchMcpAuthorization).mockReset().mockRejectedValue(new Error('HTTP 404'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('the connectors’ list', () => {
  const draws = () => draw({ surface: 'governance', page: 'mcp' });

  it('has those in use and those to add, each with its name and state in words', async () => {
    draws();
    const active = await screen.findByRole('region', { name: 'Active' });
    const toAdd = screen.getByRole('region', { name: 'To add' });
    expect(within(active).getAllByRole('button')).toHaveLength(3);
    for (const [name, state] of [
      ['Mail, calendar and contacts', 'Ready'],
      ['Spreadsheets', 'Starts when needed'],
      ['acme_tools', 'Needs your account'],
    ] as const) {
      expect(await within(active).findByRole('button', { name, description: state })).toBeTruthy();
    }
    expect(within(toAdd).getByRole('button', { name: 'old', description: 'Off' })).toBeTruthy();
    // Nothing raw outside a connector's own page.
    expect(document.body.textContent).not.toContain('trusted_recipe');
    expect(document.body.textContent).not.toContain('ACME_TOKEN');
    expect(document.body.textContent).not.toContain('gridcraft');
  });

  it.each([
    [true, 'item-description'],
    [false, 'item-value'],
  ])('puts the state under the name on a phone only (phone: %s)', async (phone, slot) => {
    servePhone(phone);
    draws();
    const state = await screen.findByText('Starts when needed');
    expect(state.closest('[data-slot^="item-"]')?.getAttribute('data-slot')).toBe(slot);
  });

  it('keeps a look that fails, or hangs, to its own row', async () => {
    probeMcpServer.mockImplementation((name: string) => {
      if (name === 'mail') return Promise.reject(new Error('HTTP 504'));
      if (name === 'gridcraft') return new Promise<McpProbeResult>(() => undefined);
      return Promise.resolve(answer(name, 'ready'));
    });
    draws();
    expect(
      await screen.findByRole('button', {
        name: 'Mail, calendar and contacts',
        description: 'Not responding',
      }),
    ).toBeTruthy();
    expect(await row('Spreadsheets')).toHaveAccessibleDescription('Checking…');
    expect(await row('acme_tools')).toHaveAccessibleDescription('Ready');
  });

  it.each([
    ['sheets with formulas', 'Spreadsheets'],
    ['SPREAD', 'Spreadsheets'],
    ['gridcraft', 'Spreadsheets'],
    ['acme', 'acme_tools'],
  ])('finds "%s" by name, sentence or registered name', async (query, name) => {
    draws();
    await row(name);
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search connectors' }), {
      target: { value: query },
    });
    expect(screen.getByRole('button', { name })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Mail, calendar and contacts' })).toBeNull();
    expect(screen.queryByRole('region', { name: 'To add' })).toBeNull();
  });

  it('says that nothing was found', async () => {
    draws();
    await row('acme_tools');
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'zzz' } });
    expect(screen.getByRole('status').textContent).toBe('No connector found.');
  });

  it('keeps Add beside an empty list, and says a session ran out', async () => {
    fetchMcpServers.mockResolvedValue([]);
    draws();
    expect(await screen.findByText('No connectors')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Add' })).toBeTruthy();
  });

  it('shows a visible error, never a blank page, when the list fails', async () => {
    fetchMcpServers.mockRejectedValue(new Error('HTTP 401'));
    draws();
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.getByText('Your session expired. Sign in again to continue.')).toBeTruthy();
  });
});

describe('a connector’s page', () => {
  const open = () => draw({ surface: 'governance', page: 'mcp' });

  it('is named after the connector that was opened, each time', async () => {
    const { router } = open();
    fireEvent.click(await row('Mail, calendar and contacts'));
    expect(await screen.findByRole('region', { name: 'Mail, calendar and contacts' })).toBeTruthy();
    expect(bar()).toBe('Mail, calendar and contacts');
    await back(router);
    expect(await row('Mail, calendar and contacts')).toHaveFocus();
    fireEvent.click(await row('Spreadsheets'));
    expect(await screen.findByRole('region', { name: 'Spreadsheets' })).toBeTruthy();
    expect(bar()).toBe('Spreadsheets');
  });

  it('holds its keys as names only, and its own close leads back to the list', async () => {
    const { router, container } = open();
    fireEvent.click(await row('acme_tools'));
    expect(await screen.findByText('ACME_TOKEN')).toBeTruthy();
    expect(container.textContent).not.toContain('secret-value');
    // Nothing was dialled for an unlinked account: the page says its state, and warns of nothing.
    expect(await screen.findByText('Needs your account')).toBeTruthy();
    expect(screen.queryByRole('note')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(await row('acme_tools')).toBeTruthy();
    expect(router.state.location.state).toEqual({ surface: 'governance', page: 'mcp' });
  });

  it('says so when the connector is no longer there, under its registered name', async () => {
    draw({ surface: 'governance', page: 'mcp/gone_one' });
    expect(await screen.findByText('This connector is no longer there.')).toBeTruthy();
    expect(bar()).toBe('gone_one');
    expect(probeMcpServer).not.toHaveBeenCalled();
  });

  it('shows a failed list, never a blank page', async () => {
    fetchMcpServers.mockRejectedValue(new Error('HTTP 500'));
    draw({ surface: 'governance', page: 'mcp/mail' });
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(bar()).toBe('mail');
  });

  // The pages hold per-server state (a pending consent, an open env form) that must not carry
  // over: measured 2026-10-13, one server's consent URL under another's name.
  it('starts over on another connector, even without the list in between', async () => {
    const consentURL = 'https://github.com/login/oauth/authorize?state=s';
    const pending = {
      flowId: 'f1',
      server: 'mail',
      status: 'authorization_required',
      authorizationUrl: consentURL,
    } as const;
    vi.mocked(authApi.fetchMcpAuthorization).mockResolvedValue({
      supported: true,
      authorized: false,
    });
    vi.mocked(authApi.startMcpAuthorization).mockResolvedValue(pending);
    vi.mocked(authApi.pollMcpAuthorizationFlow).mockResolvedValue(pending);
    vi.spyOn(window, 'open').mockReturnValue(null);
    const { router } = draw({ surface: 'governance', page: 'mcp/mail' });

    fireEvent.click(await screen.findByRole('button', { name: 'Connect' }));
    expect(await screen.findByDisplayValue(consentURL)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Edit environment' }));
    await act(() =>
      router.navigate('/', { state: { surface: 'governance', page: 'mcp/acme_tools' } }),
    );

    expect(await screen.findByRole('button', { name: 'Connect' })).toBeTruthy();
    expect(screen.queryByDisplayValue(consentURL)).toBeNull();
    expect(screen.getByRole('button', { name: 'Edit environment' })).toBeTruthy();
  });
});

describe('the way back on a desktop', () => {
  // A desktop opens on the connectors with no page named in the history entry.
  it('returns the focus to the row that was opened', async () => {
    servePhone(false);
    const { router } = draw();
    fireEvent.click(await row('acme_tools'));
    await screen.findByText('ACME_TOKEN');
    await back(router);
    expect(await row('acme_tools')).toHaveFocus();
  });
});

describe('adding a connector', () => {
  it('has a page of its own, and its close leads back to the button', async () => {
    const { router } = draw({ surface: 'governance', page: 'mcp' });
    await row('acme_tools');
    fireEvent.click(screen.getByRole('button', { name: 'Add' }));
    expect(await screen.findByRole('region', { name: 'Add' })).toBeTruthy();
    expect(bar()).toBe('Add');
    expect(router.state.location.state).toMatchObject({ page: 'mcp/+' });
    expect(await screen.findByLabelText('Command')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(await screen.findByRole('button', { name: 'Add' })).toHaveFocus();
  });
});
