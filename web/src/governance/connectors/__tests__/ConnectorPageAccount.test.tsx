import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { focusManager } from '@tanstack/react-query';
import { HttpError } from '../../../api/json';
import { servePhone } from '../../../test/settingsServer';
import type { McpProbeResult, McpServerRow } from '../../mcpApi';
import { answer, back, draw, row, server } from './harness';

// The person's account on a connector's page, through Strumenti itself, over a mocked data layer.

const fetchMcpServers = vi.fn();
const probeMcpServer = vi.fn();

vi.mock('../../../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: true, answered: true }),
}));
vi.mock('../../mcpApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpApi')>()),
  fetchMcpServers: () => fetchMcpServers() as Promise<readonly McpServerRow[]>,
  fetchConnectorTools: () => Promise.resolve([]),
  probeMcpServer: (name: string) => probeMcpServer(name) as Promise<McpProbeResult>,
}));
vi.mock('../../mcpAuthApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpAuthApi')>()),
  fetchMcpAuthorization: vi.fn(),
  startMcpAuthorization: vi.fn(),
  pollMcpAuthorizationFlow: vi.fn(),
  revokeMcpAuthorization: vi.fn(),
}));

const authApi = await import('../../mcpAuthApi');
const account = vi.mocked(authApi.fetchMcpAuthorization);

const NO_ACCOUNT = {
  supported: false,
  authorized: false,
  reason: 'it is a local (stdio) server, and there is no HTTP request to authorize',
};

const SHEETS = server('gridcraft', {
  runtime: 'box',
  title: { it: 'Fogli', en: 'Spreadsheets' },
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
  account.mockReset().mockResolvedValue(NO_ACCOUNT);
});

afterEach(() => {
  focusManager.setFocused(undefined);
  vi.unstubAllGlobals();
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
    expect(await screen.findByText('Checking…')).toBeTruthy();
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

  // The server mounts a connector after its consent is over: the look that follows it finds it on
  // its way, and nothing else would ask again.
  it('goes on looking while the connector is on its way, and then stops', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      states.linear = 'starting';
      account.mockResolvedValue(linked);
      await openPage('linear');
      expect(await screen.findByText('Starting')).toBeTruthy();
      let look: (found: McpProbeResult) => void = vi.fn();
      probeMcpServer.mockReturnValue(
        new Promise<McpProbeResult>((resolve) => {
          look = resolve;
        }),
      );
      const before = probeMcpServer.mock.calls.length;
      await act(() => vi.advanceTimersByTimeAsync(3000));
      expect(probeMcpServer.mock.calls.length).toBe(before + 1);
      expect(screen.getByText('Starting')).toBeTruthy();
      await act(async () => {
        look(answer('linear', 'connected'));
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(screen.queryByText('Starting')).toBeNull();
      await act(() => vi.advanceTimersByTimeAsync(30_000));
      expect(probeMcpServer.mock.calls.length).toBe(before + 1);
    } finally {
      vi.useRealTimers();
    }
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

  // Only the server knows which of the two it refused: the key it was sent, or the lack of an account.
  it('offers the key beside the account where the connector is sent one in a header', async () => {
    rows = [
      SHEETS,
      { ...LINEAR, envKeys: [{ key: 'MCP_HEADER_X_API_KEY', redacted: true }] },
      server('open', {
        runtime: 'remote_http',
        envKeys: [{ key: 'MCP_OAUTH_SCOPES', redacted: false }],
      }),
    ];
    states.linear = 'sign_in';
    states.open = 'sign_in';
    account.mockResolvedValue({ supported: true, authorized: false });
    const { router } = await openPage('linear');
    expect(await screen.findByText('The access key is missing or was refused.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Change the key' })).toBeTruthy();
    expect(
      within(await screen.findByRole('region', { name: 'Your account' })).getByRole('button', {
        name: 'Connect',
      }),
    ).toBeTruthy();
    await back(router);
    fireEvent.click(await row('open'));
    expect(await screen.findByRole('button', { name: 'Connect' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Change the key' })).toBeNull();
  });

  it('says it could not read an account the connector wants', async () => {
    states.linear = 'sign_in';
    account.mockRejectedValue(new Error('HTTP 500'));
    await openPage('linear');
    expect(await screen.findByText('Your account could not be read.')).toBeTruthy();
    expect(screen.queryByText('The access key is missing or was refused.')).toBeNull();
  });
});

// Ruling J: a supported connector that works without an account can still be given one, from its
// technical details.
describe('“Connect an account”, in the details', () => {
  const offer = () => screen.queryByRole('button', { name: 'Connect an account', hidden: true });
  const press = async () => {
    fireEvent.click(
      await screen.findByRole('button', { name: 'Connect an account', hidden: true }),
    );
    return screen.findByRole('region', { name: 'Your account' });
  };
  const pending = {
    flowId: 'f1',
    server: 'linear',
    status: 'authorization_required',
    authorizationUrl: 'https://linear.app/oauth/authorize?state=s',
  } as const;

  beforeEach(() => {
    account.mockResolvedValue({ supported: true, authorized: false });
    vi.mocked(authApi.startMcpAuthorization).mockReset().mockResolvedValue(pending);
    vi.mocked(authApi.pollMcpAuthorizationFlow).mockReset().mockResolvedValue(pending);
    vi.spyOn(window, 'open').mockReturnValue(null);
  });

  it.each(['ready', 'error'])('runs the same consent when the state is %s', async (state) => {
    states.linear = state;
    const { container } = await openPage('linear');
    const button = await screen.findByRole('button', { name: 'Connect an account', hidden: true });
    expect(details(container).contains(button)).toBe(true);
    expect(screen.queryByRole('region', { name: 'Your account' })).toBeNull();
    const part = await press();
    expect(await within(part).findByDisplayValue(pending.authorizationUrl)).toBeTruthy();
    expect(authApi.startMcpAuthorization).toHaveBeenCalledWith('linear', undefined);
    expect(offer()).toBeNull();
  });

  // The button goes with its press, and the account's part comes far above it.
  it('takes the focus and the view to “Your account”, once', async () => {
    const seen = vi.fn();
    Element.prototype.scrollIntoView = seen;
    try {
      await openPage('linear');
      const part = await press();
      expect(part).toHaveFocus();
      expect(part.className).toContain('focus-visible:ring-2');
      expect(seen.mock.contexts).toEqual([part]);
      const link = await within(part).findByDisplayValue(pending.authorizationUrl);
      link.focus();
      await otherTabAndBack();
      expect(link).toHaveFocus();
      expect(seen).toHaveBeenCalledTimes(1);
    } finally {
      Reflect.deleteProperty(Element.prototype, 'scrollIntoView');
    }
  });

  it('leaves the focus where it is when the account is there from the start', async () => {
    states.linear = 'sign_in';
    await openPage('linear');
    const part = await screen.findByRole('region', { name: 'Your account' });
    expect(part.contains(document.activeElement)).toBe(false);
    const connect = within(part).getByRole('button', { name: 'Connect' });
    connect.focus();
    fireEvent.click(connect);
    await within(part).findByDisplayValue(pending.authorizationUrl);
    expect(part).not.toHaveFocus();
  });

  it('says in “Your account” that the start was refused', async () => {
    vi.mocked(authApi.startMcpAuthorization).mockRejectedValue(new HttpError(502, 'no discovery'));
    const { container } = await openPage('linear');
    const part = await press();
    expect((await within(part).findByRole('alert')).textContent).toContain(
      'The connection did not work.',
    );
    expect(details(container).textContent).toContain('no discovery');
  });

  it('comes back once the account is disconnected', async () => {
    let authorized = true;
    account.mockImplementation(() => Promise.resolve({ supported: true, authorized }));
    vi.mocked(authApi.revokeMcpAuthorization)
      .mockReset()
      .mockImplementation(() => {
        authorized = false;
        return Promise.resolve({ removed: true });
      });
    await openPage('linear');
    fireEvent.click(await screen.findByRole('button', { name: 'Disconnect' }));
    expect(
      await screen.findByRole('button', { name: 'Connect an account', hidden: true }),
    ).toBeTruthy();
    expect(screen.queryByRole('region', { name: 'Your account' })).toBeNull();
  });

  it('is not offered by a connector that takes no account', async () => {
    account.mockResolvedValue(NO_ACCOUNT);
    await openPage('linear');
    expect(await screen.findByText('Ready')).toBeTruthy();
    expect(offer()).toBeNull();
  });
});
