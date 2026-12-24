import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { focusManager } from '@tanstack/react-query';
import { HttpError } from '../../../api/json';
import { servePhone } from '../../../test/settingsServer';
import type { McpEnvChip, McpProbeResult, McpServerRow } from '../../mcpApi';
import { answer, back, bar, draw, inSight, row, server } from './harness';

// A connector's page, through Strumenti itself, over a mocked data layer.

const fetchMcpServers = vi.fn();
const probeMcpServer = vi.fn();
const setMcpServerEnabled = vi.fn();
const removeMcpServer = vi.fn();
const whatsappConnectStatus = vi.fn();

vi.mock('../../../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: true, answered: true }),
}));
vi.mock('../../mcpApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpApi')>()),
  fetchMcpServers: () => fetchMcpServers() as Promise<readonly McpServerRow[]>,
  probeMcpServer: (name: string) => probeMcpServer(name) as Promise<McpProbeResult>,
  setMcpServerEnabled: (name: string, on: boolean) =>
    setMcpServerEnabled(name, on) as Promise<unknown>,
  removeMcpServer: (name: string) => removeMcpServer(name) as Promise<void>,
  whatsappConnectStatus: () => whatsappConnectStatus() as Promise<unknown>,
}));
vi.mock('../../mcpAuthApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpAuthApi')>()),
  fetchMcpAuthorization: vi.fn(),
  startMcpAuthorization: vi.fn(),
  pollMcpAuthorizationFlow: vi.fn(),
}));

const authApi = await import('../../mcpAuthApi');
const account = vi.mocked(authApi.fetchMcpAuthorization);

const NO_ACCOUNT = {
  supported: false,
  authorized: false,
  reason: 'it is a local (stdio) server, and there is no HTTP request to authorize',
};

const SHEETS = server('gridcraft', {
  source: 'recipe:gridcraft',
  riskPolicy: 'trusted',
  runtime: 'box',
  startupState: 'unknown',
  profiles: ['work'],
  // A value no answer should carry, so that a page printing a whole chip is caught.
  envKeys: [
    { key: 'SHEETS_TOKEN', redacted: true, value: 'secret-value' } as McpEnvChip,
    { key: 'SHEETS_ORG', redacted: false },
  ],
  lastError: 'spawn failed',
  title: { it: 'Fogli', en: 'Spreadsheets' },
  about: { it: '', en: 'Aura makes and edits sheets with formulas.' },
  icon: 'table-2',
});
const LINEAR = server('linear', { runtime: 'remote_http' });

let rows: McpServerRow[];
let states: Record<string, string>;

const openPage = async (name: string) => {
  const view = draw({ surface: 'governance', page: 'mcp' });
  fireEvent.click(await row(name));
  await screen.findByRole('switch', { name: 'Aura can use it' });
  return view;
};
const use = () => screen.getByRole('switch', { name: 'Aura can use it' });
const details = (container: HTMLElement) => {
  const found = container.querySelector('details');
  if (found === null) throw new Error('no technical details on the page');
  return found;
};
const otherTabAndBack = () =>
  act(async () => {
    focusManager.setFocused(false);
    focusManager.setFocused(true);
    await Promise.resolve();
  });

beforeEach(() => {
  servePhone(true);
  rows = [SHEETS, LINEAR];
  states = { gridcraft: 'ready', linear: 'ready' };
  fetchMcpServers.mockReset().mockImplementation(() => Promise.resolve(rows));
  probeMcpServer
    .mockReset()
    .mockImplementation((name: string) => Promise.resolve(answer(name, states[name] ?? 'error')));
  setMcpServerEnabled.mockReset().mockResolvedValue({ name: 'gridcraft' });
  removeMcpServer.mockReset().mockResolvedValue(undefined);
  whatsappConnectStatus.mockReset().mockResolvedValue({ paired: true, jid: '393331234567@s.wa' });
  account.mockReset().mockResolvedValue(NO_ACCOUNT);
});

afterEach(() => {
  focusManager.setFocused(undefined);
  vi.unstubAllGlobals();
});

describe('a connector’s page', () => {
  it('says what it is, how it stands, whether Aura can use it, and keeps the rest closed', async () => {
    const { container } = await openPage('Spreadsheets');
    expect(await screen.findByText('Ready')).toBeTruthy();
    const read = inSight(container);
    const order = ['Aura makes and edits sheets', 'Ready', 'Aura can use it'];
    expect(order.map((text) => read.indexOf(text))).toEqual(
      order.map((text) => read.indexOf(text)).sort((a, b) => a - b),
    );
    expect(details(container).open).toBe(false);
    // No account to link: no such part, and the server's sentence stays in the details.
    await waitFor(() => {
      expect(details(container).textContent).toContain(NO_ACCOUNT.reason);
    });
    expect(screen.queryByRole('region', { name: 'Your account' })).toBeNull();
    for (const raw of [
      /MCP/,
      /server/i,
      /probe/i,
      /token/i,
      /trusted_recipe/,
      /recipe:/,
      /gridcraft/,
    ]) {
      expect(read).not.toMatch(raw);
    }
  });

  it('holds the raw fields, the look, the errors and the keys by name in the details', async () => {
    probeMcpServer.mockResolvedValue(
      answer('gridcraft', 'error', { detail: 'dial failed', err: 'connection refused' }),
    );
    const { container } = await openPage('Spreadsheets');
    await screen.findByText('Not responding');
    const held = within(details(container));
    for (const text of [
      'Technical details',
      'Registered name',
      'gridcraft',
      'Source',
      'recipe:gridcraft',
      'Trust',
      'trusted_recipe',
      'Risk policy',
      'trusted',
      'Runtime',
      'box',
      'Startup',
      'unknown',
      'Auth status',
      'ok',
      'Profiles',
      'work',
      'Tools',
      '0',
      'dial failed',
      'connection refused',
      'spawn failed',
      'SHEETS_TOKEN',
      'SHEETS_ORG',
    ]) {
      expect(held.getAllByText(text).length, text).toBeGreaterThan(0);
    }
    expect(held.getAllByText(/hidden/)).toHaveLength(1);
    expect(container.innerHTML).not.toContain('secret-value');
  });

  it('shows the tool count of a look that was made, and none for one that dialled nothing', async () => {
    states.linear = 'asleep';
    const { router, container } = await openPage('Spreadsheets');
    await screen.findByText('Ready');
    expect(within(details(container)).getByText('3')).toBeTruthy();
    await back(router);
    fireEvent.click(await row('linear'));
    await screen.findByText('Starts when needed');
    expect(details(container).textContent).not.toContain('Probe result');
  });

  it('has no connect part of WhatsApp’s on another connector, and no close cross', async () => {
    await openPage('Spreadsheets');
    expect(whatsappConnectStatus).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: 'Close' })).toBeNull();
  });

  it('gives WhatsApp’s account its own part, with the number in words', async () => {
    rows = [server('whatsapp', { source: 'recipe:whatsapp' })];
    states.whatsapp = 'connected';
    const { container } = await openPage('whatsapp');
    const part = await screen.findByRole('region', { name: 'Your account' });
    expect(await within(part).findByText('+393331234567')).toBeTruthy();
    expect(inSight(container)).not.toContain('@s.wa');
    expect(within(part).getByRole('button', { name: 'Unlink' })).toBeTruthy();
  });

  it('keeps quotes and a very long name as they are', async () => {
    const name = `"my" <${'long'.repeat(40)}>`;
    rows = [server(name)];
    states[name] = 'ready';
    await openPage(name);
    expect(screen.getByRole('region', { name })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Remove', hidden: true }));
    expect(await screen.findByRole('alertdialog', { name: `Remove "${name}"?` })).toBeTruthy();
  });
});

describe('“Aura can use it”', () => {
  it('moves at once, asks once however often it is tapped, and reads the state again', async () => {
    let answerNow: () => void = () => undefined;
    setMcpServerEnabled.mockImplementation(
      () =>
        new Promise((resolve) => {
          answerNow = () => {
            resolve({});
          };
        }),
    );
    await openPage('Spreadsheets');
    await screen.findByText('Ready');
    const looks = probeMcpServer.mock.calls.length;
    fireEvent.click(use());
    fireEvent.click(use());
    expect(use().getAttribute('aria-checked')).toBe('false');
    expect(use()).toBeDisabled();
    await waitFor(() => {
      expect(setMcpServerEnabled).toHaveBeenCalledTimes(1);
    });
    expect(setMcpServerEnabled).toHaveBeenCalledWith('gridcraft', false);
    rows = [{ ...SHEETS, startupState: 'disabled' }, LINEAR];
    states.gridcraft = 'off';
    act(() => {
      answerNow();
    });
    expect(await screen.findByText('Off')).toBeTruthy();
    expect(probeMcpServer.mock.calls.length).toBeGreaterThan(looks);
    expect(use().getAttribute('aria-checked')).toBe('false');
    expect(use()).not.toBeDisabled();
  });

  it.each([
    [500, 'It could not be changed. The reason is in Technical details.'],
    [403, 'You are not allowed to change it.'],
  ])(
    'goes back when refused (%d), with the server’s words in the details',
    async (status, said) => {
      setMcpServerEnabled.mockRejectedValue(new HttpError(status, 'registry is read only'));
      const { container } = await openPage('Spreadsheets');
      fireEvent.click(use());
      expect(await screen.findByText(said)).toBeTruthy();
      expect(use().getAttribute('aria-checked')).toBe('true');
      expect(inSight(container)).not.toContain('read only');
      expect(details(container).textContent).toContain('registry is read only');
    },
  );

  it.each([
    ['disabled', false],
    ['left_out', false],
    ['blocked', true],
  ])('reads a %s connector as off', async (startupState, locked) => {
    rows = [{ ...SHEETS, startupState }, LINEAR];
    states.gridcraft = 'off';
    await openPage('Spreadsheets');
    expect(use().getAttribute('aria-checked')).toBe('false');
    expect(account).not.toHaveBeenCalledWith('gridcraft');
    if (locked) {
      expect(use()).toBeDisabled();
      expect(screen.getByText('It is blocked and cannot be switched on from here.')).toBeTruthy();
      return;
    }
    fireEvent.click(use());
    await waitFor(() => {
      expect(setMcpServerEnabled).toHaveBeenCalledWith('gridcraft', true);
    });
  });

  it('does not touch another connector when its answer comes late', async () => {
    let refuse: () => void = () => undefined;
    setMcpServerEnabled.mockImplementation(
      () =>
        new Promise((_, reject) => {
          refuse = () => {
            reject(new HttpError(500, 'late words'));
          };
        }),
    );
    const { router, container } = await openPage('Spreadsheets');
    fireEvent.click(use());
    await back(router);
    fireEvent.click(await row('linear'));
    await screen.findByRole('switch', { name: 'Aura can use it' });
    await act(async () => {
      refuse();
      // The answer travels through the query library's own timers.
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    expect(use().getAttribute('aria-checked')).toBe('true');
    expect(use()).not.toBeDisabled();
    expect(container.textContent).not.toContain('late words');
    expect(screen.queryByRole('alert')).toBeNull();
  });
});

describe('the account', () => {
  const linked = { supported: true, authorized: true };

  it.each([
    ['sign_in', linked, 'Access is no longer accepted: connect it again.', 'Connect'],
    [
      'sign_in',
      { supported: true, authorized: false, expired: true },
      'Access has expired: connect it again.',
      'Connect',
    ],
    [
      'sign_in',
      { supported: true, authorized: false },
      'Connect it so that Aura can use it for you.',
      'Connect',
    ],
    ['connected', linked, 'Connected', 'Connect again'],
  ])('follows the state %s', async (state, held, said, button) => {
    states.linear = state;
    account.mockResolvedValue(held);
    await openPage('linear');
    const part = await screen.findByRole('region', { name: 'Your account' });
    expect(await within(part).findByText(said)).toBeTruthy();
    expect(within(part).getByRole('button', { name: button })).toBeTruthy();
    if (state === 'sign_in') expect(screen.queryByText('Connected')).toBeNull();
  });

  // Answering without an account is not wanting one: a connector keyed by a header.
  it('has no account part where the connector works without one', async () => {
    account.mockResolvedValue({ supported: true, authorized: false });
    await openPage('linear');
    expect(await screen.findByText('Ready')).toBeTruthy();
    await waitFor(() => {
      expect(account).toHaveBeenCalledWith('linear');
    });
    expect(screen.queryByRole('region', { name: 'Your account' })).toBeNull();
  });

  it('keeps a consent under way while the connector is looked at again', async () => {
    states.linear = 'sign_in';
    account.mockResolvedValue({ supported: true, authorized: false });
    const pending = {
      flowId: 'f1',
      server: 'linear',
      status: 'authorization_required',
      authorizationUrl: 'https://linear.app/oauth/authorize?state=s',
    } as const;
    vi.mocked(authApi.startMcpAuthorization).mockResolvedValue(pending);
    vi.mocked(authApi.pollMcpAuthorizationFlow).mockResolvedValue(pending);
    vi.spyOn(window, 'open').mockReturnValue(null);
    await openPage('linear');
    fireEvent.click(await screen.findByRole('button', { name: 'Connect' }));
    expect(await screen.findByDisplayValue(pending.authorizationUrl)).toBeTruthy();
    probeMcpServer.mockReturnValue(new Promise(() => undefined));
    await otherTabAndBack();
    expect(screen.getByText('Checking…')).toBeTruthy();
    expect(screen.getByDisplayValue(pending.authorizationUrl)).toBeTruthy();
  });

  it('follows a consent given, or revoked, in another tab', async () => {
    states.linear = 'sign_in';
    account.mockResolvedValue({ supported: true, authorized: false });
    await openPage('linear');
    expect(await screen.findByText('Needs your account')).toBeTruthy();
    states.linear = 'connected';
    account.mockResolvedValue(linked);
    await otherTabAndBack();
    expect(await screen.findByRole('button', { name: 'Disconnect' })).toBeTruthy();
    expect(screen.queryByText('Needs your account')).toBeNull();
    states.linear = 'sign_in';
    account.mockResolvedValue({ supported: true, authorized: false, expired: true });
    await otherTabAndBack();
    expect(await screen.findByText('Access has expired: connect it again.')).toBeTruthy();
    expect(screen.getByText('Needs your account')).toBeTruthy();
  });

  it('says that the key is refused where there is no account, and leads to the editor', async () => {
    states.gridcraft = 'sign_in';
    const { container } = await openPage('Spreadsheets');
    expect(await screen.findByText('The access key is missing or was refused.')).toBeTruthy();
    expect(screen.queryByRole('region', { name: 'Your account' })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Change the key' }));
    expect(details(container).open).toBe(true);
    expect(screen.getByRole('button', { name: 'Save changes' })).toBeTruthy();
  });

  it('says it could not read an account the connector wants', async () => {
    states.linear = 'sign_in';
    account.mockRejectedValue(new Error('HTTP 500'));
    await openPage('linear');
    expect(await screen.findByText('Your account could not be read.')).toBeTruthy();
    expect(screen.queryByText('The access key is missing or was refused.')).toBeNull();
  });
});

describe('“Remove”, in the details', () => {
  const ask = async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Remove', hidden: true }));
    return screen.findByRole('alertdialog');
  };

  it('asks first, with the safe answer focused, and Escape keeps it', async () => {
    await openPage('Spreadsheets');
    const dialog = await ask();
    expect(within(dialog).getByText('Remove "Spreadsheets"?')).toBeTruthy();
    expect(within(dialog).getByRole('button', { name: 'Keep' })).toHaveFocus();
    fireEvent.keyDown(document, { key: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('alertdialog')).toBeNull();
    });
    expect(removeMcpServer).not.toHaveBeenCalled();
  });

  it('removes, then shows the list and says nothing about it being gone', async () => {
    removeMcpServer.mockImplementation(() => {
      rows = [LINEAR];
      return Promise.resolve();
    });
    const { router } = await openPage('Spreadsheets');
    fireEvent.click(within(await ask()).getByRole('button', { name: 'Remove' }));
    expect(await row('linear')).toBeTruthy();
    expect(removeMcpServer).toHaveBeenCalledWith('gridcraft');
    expect(router.state.location.state).toEqual({ surface: 'governance', page: 'mcp' });
    expect(screen.queryByText('This connector is no longer there.')).toBeNull();
  });

  it('is not told about its own removal when the list is read before the answer', async () => {
    let done: () => void = () => undefined;
    removeMcpServer.mockImplementation(() => {
      rows = [LINEAR];
      return new Promise<void>((resolve) => {
        done = () => {
          resolve();
        };
      });
    });
    await openPage('Spreadsheets');
    fireEvent.click(within(await ask()).getByRole('button', { name: 'Remove' }));
    await otherTabAndBack();
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    expect(screen.queryByText('This connector is no longer there.')).toBeNull();
    act(() => {
      done();
    });
    expect(await row('linear')).toBeTruthy();
    expect(screen.queryByText('This connector is no longer there.')).toBeNull();
  });

  it('keeps the question open and explains a refused removal', async () => {
    removeMcpServer.mockRejectedValue(new HttpError(500, 'boom'));
    const { container } = await openPage('Spreadsheets');
    const dialog = await ask();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Remove' }));
    expect((await within(dialog).findByRole('alert')).textContent).toContain(
      'It could not be removed.',
    );
    expect(details(container).textContent).toContain('boom');
  });

  it('is not offered for a connector that cannot be removed', async () => {
    rows = [{ ...SHEETS, removable: false }, LINEAR];
    await openPage('Spreadsheets');
    expect(screen.queryByRole('button', { name: 'Remove', hidden: true })).toBeNull();
  });

  it('takes nobody back when its answer arrives after the page was left', async () => {
    let done: () => void = () => undefined;
    removeMcpServer.mockImplementation(
      () =>
        new Promise<void>((resolve) => {
          done = () => {
            resolve();
          };
        }),
    );
    const { router } = await openPage('Spreadsheets');
    fireEvent.click(within(await ask()).getByRole('button', { name: 'Remove' }));
    await back(router);
    fireEvent.click(await row('linear'));
    await screen.findByRole('switch', { name: 'Aura can use it' });
    await act(async () => {
      done();
      // The answer travels through the query library's own timers.
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    expect(bar()).toBe('linear');
  });
});

describe('a connector that is gone', () => {
  it('leads a history entry naming it back to the list, with a sentence', async () => {
    const { router } = draw({ surface: 'governance', page: 'mcp/gone_one' });
    expect(await screen.findByText('This connector is no longer there.')).toBeTruthy();
    expect(router.state.location.state).toEqual({ surface: 'governance', page: 'mcp' });
    expect(probeMcpServer).not.toHaveBeenCalledWith('gone_one');
    fireEvent.click(await row('linear'));
    await screen.findByRole('switch', { name: 'Aura can use it' });
    await back(router);
    await row('linear');
    expect(screen.queryByText('This connector is no longer there.')).toBeNull();
  });

  it('is no longer mentioned after another of Strumenti’s pages', async () => {
    const { router } = draw({ surface: 'governance', page: 'mcp/gone_one' });
    await screen.findByText('This connector is no longer there.');
    await act(() => router.navigate('/', { state: { surface: 'governance' } }));
    fireEvent.click(await row('Activity log'));
    await back(router);
    fireEvent.click(await row('Connectors'));
    await row('linear');
    expect(screen.queryByText('This connector is no longer there.')).toBeNull();
  });

  it('is noticed when a removal finds it already gone', async () => {
    removeMcpServer.mockImplementation(() => {
      rows = [LINEAR];
      return Promise.reject(new HttpError(404, 'mcp server not found'));
    });
    await openPage('Spreadsheets');
    fireEvent.click(screen.getByRole('button', { name: 'Remove', hidden: true }));
    fireEvent.click(
      within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Remove' }),
    );
    expect(await screen.findByText('This connector is no longer there.')).toBeTruthy();
  });

  it('does the same when it is removed elsewhere while its page is open', async () => {
    await openPage('Spreadsheets');
    rows = [LINEAR];
    await otherTabAndBack();
    expect(await screen.findByText('This connector is no longer there.')).toBeTruthy();
    expect(await row('linear')).toBeTruthy();
  });

  it('never reads "Not responding" for a look that finds no connector', async () => {
    const view = draw({ surface: 'governance', page: 'mcp' });
    await row('Spreadsheets');
    probeMcpServer.mockRejectedValue(new HttpError(404, 'mcp server not found'));
    await act(() => view.client.invalidateQueries({ queryKey: ['governance', 'mcp', 'probe'] }));
    rows = [LINEAR];
    fireEvent.click(await row('Spreadsheets'));
    expect(await screen.findByText('This connector is no longer there.')).toBeTruthy();
  });

  it('shows a failed list, never a blank page', async () => {
    fetchMcpServers.mockRejectedValue(new Error('HTTP 500'));
    draw({ surface: 'governance', page: 'mcp/mail' });
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(bar()).toBe('mail');
  });
});
