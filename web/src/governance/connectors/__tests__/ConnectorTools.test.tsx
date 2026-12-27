import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { focusManager } from '@tanstack/react-query';
import i18n from 'i18next';
import { HttpError } from '../../../api/json';
import { servePhone } from '../../../test/settingsServer';
import type { ConnectorTool, McpServerRow, ToolAnswer } from '../../mcpApi';
import { answer, draw, inSight, row, server } from './harness';

// What Aura does alone with a connector, what she asks first and what is forbidden, on the
// connector's page, over a mocked data layer.

const fetchMcpServers = vi.fn();
const fetchConnectorTools = vi.fn();
const setMcpServerEnabled = vi.fn();

vi.mock('../../../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: true, answered: true }),
}));
vi.mock('../../mcpApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpApi')>()),
  fetchMcpServers: () => fetchMcpServers() as Promise<readonly McpServerRow[]>,
  probeMcpServer: (name: string) => Promise.resolve(answer(name, 'ready')),
  fetchConnectorTools: (name: string) =>
    fetchConnectorTools(name) as Promise<readonly ConnectorTool[]>,
  setMcpServerEnabled: () => setMcpServerEnabled() as Promise<unknown>,
}));
vi.mock('../../mcpAuthApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpAuthApi')>()),
  fetchMcpAuthorization: () => Promise.resolve({ supported: false, authorized: false }),
}));

const tool = (name: string, title: string, reply: ToolAnswer): ConnectorTool => ({
  name,
  title,
  answer: reply,
});
const SEND = tool('send_message', 'Send a message', 'asks');
const DELETE = tool('delete_message_forever', '', 'asks');
const LIST = tool('list_events', 'Appointments', 'runs');
const READ = tool('read_mail', '', 'runs');
const MOVE = tool('move_message', 'Move a message', 'forbidden');

const openPage = async () => {
  const view = draw({ surface: 'governance', page: 'mcp' });
  fireEvent.click(await row('mail'));
  await screen.findByRole('switch', { name: 'Aura can use it' });
  return view;
};
const card = (name: string) => screen.findByRole('region', { name });
const alone = () => screen.getByText('Aura does it alone').closest('details');
const otherTabAndBack = () =>
  act(async () => {
    focusManager.setFocused(false);
    focusManager.setFocused(true);
    await Promise.resolve();
  });

beforeEach(() => {
  servePhone(true);
  fetchMcpServers.mockReset().mockResolvedValue([server('mail')]);
  fetchConnectorTools.mockReset().mockResolvedValue([DELETE, READ, LIST, SEND]);
  setMcpServerEnabled.mockReset().mockResolvedValue({});
});

afterEach(async () => {
  focusManager.setFocused(undefined);
  vi.unstubAllGlobals();
  await act(() => i18n.changeLanguage('en'));
});

describe('a connector’s tools', () => {
  it('keeps in view what Aura asks about, and what she does alone as a number that opens', async () => {
    const { container } = await openPage();
    const asks = await card('Aura asks you first');
    expect(within(asks).getByText('Send a message')).toBeTruthy();
    // No title of its own: its name, readable.
    expect(within(asks).getByText('Delete message forever')).toBeTruthy();
    expect(within(asks).queryByText('Appointments')).toBeNull();

    const more = alone();
    expect(more?.open).toBe(false);
    expect(more?.querySelector('summary')?.textContent).toBe('Aura does it alone2');
    expect(within(more as HTMLElement).getByText('Appointments')).toBeTruthy();
    expect(within(more as HTMLElement).getByText('Read mail')).toBeTruthy();

    expect(screen.queryByText('Forbidden by you')).toBeNull();
    expect(inSight(container)).not.toMatch(/_|MCP|server/i);
    expect(fetchConnectorTools).toHaveBeenCalledWith('mail');
  });

  it('stands above the technical details', async () => {
    await openPage();
    const asks = await card('Aura asks you first');
    const technical = screen.getByText('Technical details');
    expect(asks.compareDocumentPosition(technical)).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
  });

  it('says what is forbidden, when something is', async () => {
    fetchConnectorTools.mockResolvedValue([MOVE]);
    await openPage();
    expect(within(await card('Forbidden by you')).getByText('Move a message')).toBeTruthy();
    expect(within(await card('Aura asks you first')).getByText('Nothing.')).toBeTruthy();
    expect(screen.queryByText('Aura does it alone')).toBeNull();
  });

  it('says when the list comes, for a connector with no tools yet', async () => {
    fetchConnectorTools.mockResolvedValue([]);
    await openPage();
    expect(await screen.findByText('The list comes when the connector starts.')).toBeTruthy();
    expect(screen.queryByText('Aura asks you first')).toBeNull();
  });

  it('says that the list could not be read, and leaves the page usable', async () => {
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
  it('follows a rule changed elsewhere, and does not stand by an old list it cannot read again', async () => {
    fetchConnectorTools.mockResolvedValue([LIST]);
    await openPage();
    expect(await screen.findByText('Aura does it alone')).toBeTruthy();
    fetchConnectorTools.mockResolvedValue([{ ...LIST, answer: 'asks' }]);
    await otherTabAndBack();
    expect(within(await card('Aura asks you first')).getByText('Appointments')).toBeTruthy();
    await waitFor(() => {
      expect(screen.queryByText('Aura does it alone')).toBeNull();
    });
    fetchConnectorTools.mockRejectedValue(new Error('HTTP 500'));
    await otherTabAndBack();
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(screen.queryByText('Appointments')).toBeNull();
  });

  it('is read again once the connector is switched', async () => {
    fetchConnectorTools.mockResolvedValue([]);
    await openPage();
    await screen.findByText('The list comes when the connector starts.');
    fetchConnectorTools.mockResolvedValue([SEND]);
    fireEvent.click(screen.getByRole('switch', { name: 'Aura can use it' }));
    expect(within(await card('Aura asks you first')).getByText('Send a message')).toBeTruthy();
  });

  it('speaks Italian too', async () => {
    fetchConnectorTools.mockResolvedValue([SEND, LIST, MOVE]);
    await openPage();
    await card('Aura asks you first');
    await act(() => i18n.changeLanguage('it'));
    expect(await card('Aura ti chiede prima')).toBeTruthy();
    expect(screen.getByText('Aura lo fa da sola')).toBeTruthy();
    expect(await card('Vietato da te')).toBeTruthy();
  });
});
