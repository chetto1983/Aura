import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { focusManager } from '@tanstack/react-query';
import i18n from 'i18next';
import { HttpError } from '../../../api/json';
import { servePhone } from '../../../test/settingsServer';
import type { ConnectorTool, McpProbeResult, McpServerRow, ToolAnswer } from '../../mcpApi';
import { answer, back, draw, inSight, row, server } from './harness';

// What Aura does alone with a connector, what she asks first and what is forbidden, on the
// connector's page, over a mocked data layer.

const fetchMcpServers = vi.fn();
const fetchConnectorTools = vi.fn();
const probeMcpServer = vi.fn();
const setMcpServerEnabled = vi.fn();

vi.mock('../../../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: true, answered: true }),
}));
vi.mock('../../mcpApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpApi')>()),
  fetchMcpServers: () => fetchMcpServers() as Promise<readonly McpServerRow[]>,
  probeMcpServer: (name: string) => probeMcpServer(name) as Promise<McpProbeResult>,
  fetchConnectorTools: (name: string) =>
    fetchConnectorTools(name) as Promise<readonly ConnectorTool[]>,
  setMcpServerEnabled: () => setMcpServerEnabled() as Promise<unknown>,
}));
vi.mock('../../mcpAuthApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpAuthApi')>()),
  fetchMcpAuthorization: () => Promise.resolve({ supported: false, authorized: false }),
}));

const tool = (name: string, title: string, reply: ToolAnswer): ConnectorTool => ({
  tool: `mail__${name}`,
  name,
  title,
  answer: reply,
});
const SEND = tool('send_message', 'Send a message', 'asks');
const DELETE = tool('delete_message_forever', '', 'asks');
const LIST = tool('list_events', 'Appointments', 'runs');
const READ = tool('read_mail', '', 'runs');
const MOVE = tool('move_message', 'Move a message', 'forbidden');

const NONE_YET = 'The list comes when the connector starts.';

const openPage = async () => {
  const view = draw({ surface: 'governance', page: 'mcp' });
  fireEvent.click(await row('mail'));
  await screen.findByRole('switch', { name: 'Aura can use it' });
  return view;
};
/** A card by its name, which opens onto its tools. */
const card = async (name: string) => {
  const found = (await screen.findByText(name)).closest('details');
  if (found === null) throw new Error(`"${name}" does not open`);
  return found;
};
const count = (found: HTMLElement) =>
  found.querySelector('summary [data-slot="item-value"]')?.textContent;
const otherTabAndBack = () =>
  act(async () => {
    focusManager.setFocused(false);
    focusManager.setFocused(true);
    await Promise.resolve();
  });
const settle = () =>
  act(async () => {
    // The answers travel through the query library's own timers.
    await new Promise((resolve) => setTimeout(resolve, 100));
  });

beforeEach(() => {
  servePhone(true);
  fetchMcpServers.mockReset().mockResolvedValue([server('mail')]);
  fetchConnectorTools.mockReset().mockResolvedValue([DELETE, READ, LIST, SEND]);
  setMcpServerEnabled.mockReset().mockResolvedValue({});
  probeMcpServer
    .mockReset()
    .mockImplementation((name: string) => Promise.resolve(answer(name, 'ready')));
});

afterEach(async () => {
  focusManager.setFocused(undefined);
  vi.unstubAllGlobals();
  await act(() => i18n.changeLanguage('en'));
});

describe('a connector’s tools', () => {
  it('are three closed cards, each with its number, that open onto their tools', async () => {
    fetchConnectorTools.mockResolvedValue([DELETE, READ, LIST, MOVE, SEND]);
    const { container } = await openPage();
    const asks = await card('Aura asks you first');
    const alone = await card('Aura does it alone');
    const forbidden = await card('Forbidden by you');
    const cards = [asks, alone, forbidden];
    expect([...container.querySelectorAll('details')].slice(0, 3)).toEqual(cards);
    expect(cards.map((found) => [found.open, count(found)])).toEqual([
      [false, '2'],
      [false, '2'],
      [false, '1'],
    ]);
    expect(within(asks).getByText('Send a message')).toBeTruthy();
    // No title of its own: its name, readable.
    expect(within(asks).getByText('Delete message forever')).toBeTruthy();
    expect(within(alone).getByText('Appointments')).toBeTruthy();
    expect(within(alone).getByText('Read mail')).toBeTruthy();
    expect(within(forbidden).getByText('Move a message')).toBeTruthy();
    for (const found of cards) expect(found.textContent).not.toMatch(/_|MCP|server/i);
    expect(inSight(container)).not.toContain('Send a message');
    expect(fetchConnectorTools).toHaveBeenCalledWith('mail');
  });

  it('stand above the technical details', async () => {
    await openPage();
    const asks = await card('Aura asks you first');
    const technical = screen.getByText('Technical details');
    expect(asks.compareDocumentPosition(technical)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  });

  it('say that she asks about nothing without a card to open, and leave out what is empty', async () => {
    fetchConnectorTools.mockResolvedValue([LIST]);
    await openPage();
    await card('Aura does it alone');
    expect(screen.getByText('Aura asks you first').closest('details')).toBeNull();
    expect(screen.getByText('Nothing')).toBeTruthy();
    expect(screen.queryByText('Forbidden by you')).toBeNull();
  });

  it('say when the list comes, for a connector with none yet', async () => {
    fetchConnectorTools.mockResolvedValue([]);
    await openPage();
    expect(await screen.findByText(NONE_YET)).toBeTruthy();
    expect(screen.queryByText('Aura asks you first')).toBeNull();
  });

  it('say that they could not be read, and leave the page usable', async () => {
    fetchConnectorTools.mockRejectedValue(new HttpError(503, 'pool closed'));
    const { container } = await openPage();
    expect((await screen.findByRole('alert')).textContent).toBe(
      'What Aura does alone and what she asks you first could not be read.',
    );
    expect(container.textContent).not.toContain('pool closed');
    expect(screen.getByText('Ready')).toBeTruthy();
    expect(screen.getByRole('switch', { name: 'Aura can use it' })).not.toBeDisabled();
    expect(screen.getByText('Technical details')).toBeTruthy();
    fetchConnectorTools.mockResolvedValue([SEND]);
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(within(await card('Aura asks you first')).getByText('Send a message')).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  // A rule changed in another tab, or no longer readable: never the old "alone".
  it('follow a rule changed elsewhere, and do not stand by an old list that cannot be read again', async () => {
    fetchConnectorTools.mockResolvedValue([LIST]);
    await openPage();
    await card('Aura does it alone');
    fetchConnectorTools.mockResolvedValue([{ ...LIST, answer: 'asks' }]);
    await otherTabAndBack();
    await waitFor(() => {
      expect(screen.queryByText('Aura does it alone')).toBeNull();
    });
    expect(within(await card('Aura asks you first')).getByText('Appointments')).toBeTruthy();
    fetchConnectorTools.mockRejectedValue(new Error('HTTP 500'));
    await otherTabAndBack();
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.queryByText('Appointments')).toBeNull();
  });

  // The rule was changed on another page: what an earlier visit read is not shown meanwhile.
  it('show nothing of a kept list until it is read again', async () => {
    fetchConnectorTools.mockResolvedValue([LIST]);
    const { router } = await openPage();
    await card('Aura does it alone');
    await back(router);
    let answerNow: (tools: readonly ConnectorTool[]) => void = () => undefined;
    fetchConnectorTools.mockReturnValue(
      new Promise((resolve) => {
        answerNow = resolve;
      }),
    );
    fireEvent.click(await row('mail'));
    expect(await screen.findByText('Loading…')).toBeTruthy();
    expect(screen.queryByText('Aura does it alone')).toBeNull();
    act(() => {
      answerNow([{ ...LIST, answer: 'asks' }]);
    });
    expect(within(await card('Aura asks you first')).getByText('Appointments')).toBeTruthy();
    expect(screen.queryByText('Aura does it alone')).toBeNull();
    expect(screen.queryByText('Loading…')).toBeNull();
  });

  it('are read again once the connector is switched', async () => {
    fetchConnectorTools.mockResolvedValue([]);
    await openPage();
    await screen.findByText(NONE_YET);
    await settle();
    fetchConnectorTools.mockResolvedValue([SEND]);
    fireEvent.click(screen.getByRole('switch', { name: 'Aura can use it' }));
    expect(within(await card('Aura asks you first')).getByText('Send a message')).toBeTruthy();
  });

  it('speak Italian too', async () => {
    fetchConnectorTools.mockResolvedValue([SEND, LIST, MOVE]);
    await openPage();
    await card('Aura asks you first');
    await act(() => i18n.changeLanguage('it'));
    for (const name of ['Aura ti chiede prima', 'Aura lo fa da sola', 'Vietato da te']) {
      expect(count(await card(name))).toBe('1');
    }
  });
});

// The tools are mounted after a consent is stored, so the first read can come before them.
describe('an empty list', () => {
  it.each(['ready', 'connected'])('is read once more when the look says %s', async (state) => {
    let lookEnds: () => void = () => undefined;
    probeMcpServer.mockImplementation(
      (name: string) =>
        new Promise((resolve) => {
          lookEnds = () => {
            resolve(answer(name, state));
          };
        }),
    );
    fetchConnectorTools.mockResolvedValue([]);
    await openPage();
    await screen.findByText(NONE_YET);
    expect(fetchConnectorTools).toHaveBeenCalledTimes(1);
    fetchConnectorTools.mockResolvedValue([SEND]);
    act(() => {
      lookEnds();
    });
    expect(within(await card('Aura asks you first')).getByText('Send a message')).toBeTruthy();
    expect(fetchConnectorTools).toHaveBeenCalledTimes(2);
  });

  it('is not asked for over and over, only once for each look', async () => {
    fetchConnectorTools.mockResolvedValue([]);
    await openPage();
    await screen.findByText('Ready');
    await settle();
    expect(fetchConnectorTools).toHaveBeenCalledTimes(2);
    await otherTabAndBack();
    await settle();
    expect(fetchConnectorTools).toHaveBeenCalledTimes(4);
  });

  it.each([
    ['asleep', []],
    ['error', []],
    ['ready', [SEND]],
  ])('is not what makes a second read when the look says %s of %j', async (state, tools) => {
    probeMcpServer.mockImplementation((name: string) => Promise.resolve(answer(name, state)));
    fetchConnectorTools.mockResolvedValue(tools);
    await openPage();
    await settle();
    expect(fetchConnectorTools).toHaveBeenCalledTimes(1);
  });
});
