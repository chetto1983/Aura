import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import i18n from 'i18next';
import { chooseOption, optionNames, shownOption } from '../../../test/chooseOption';
import { servePhone } from '../../../test/settingsServer';
import type { ConnectorTool, McpProbeResult, McpServerRow, ToolAnswer } from '../../mcpApi';
import { answer, draw, row, server } from './harness';

// The person chooses what Aura does with each tool of a connector, over a stand-in server that keeps
// the answers: the page shows what the server says after a change, never what was asked of it.

const fetchConnectorTools = vi.fn();

vi.mock('../../../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: true, answered: true }),
}));
vi.mock('../../mcpApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpApi')>()),
  fetchMcpServers: () => Promise.resolve<readonly McpServerRow[]>([server('mail')]),
  probeMcpServer: (name: string) => Promise.resolve<McpProbeResult>(answer(name, 'ready')),
  fetchConnectorTools: (name: string) =>
    fetchConnectorTools(name) as Promise<readonly ConnectorTool[]>,
}));
vi.mock('../../mcpAuthApi', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../mcpAuthApi')>()),
  fetchMcpAuthorization: () => Promise.resolve({ supported: false, authorized: false }),
}));

const SEND = 'Send a message: what Aura does';
const DELETE = 'Delete a message: what Aura does';
const LIST = 'Appointments: what Aura does';

let answers: Record<string, ToolAnswer>;
let sent: { method: string; url: string; body: unknown }[];
/** What a write comes to. A test can hold it, fail it, or make the server decide otherwise. */
let onWrite: (tool: string, wanted: ToolAnswer) => Promise<number>;

const save = (tool: string, wanted: ToolAnswer) => {
  answers[tool] = wanted;
  return Promise.resolve(200);
};
const list = (): readonly ConnectorTool[] => [
  {
    tool: 'mail__send_message',
    name: 'send_message',
    title: 'Send a message',
    answer: answers.mail__send_message ?? 'asks',
  },
  {
    tool: 'mail__delete_cut_1f2e',
    name: 'delete_message',
    title: 'Delete a message',
    answer: answers.mail__delete_cut_1f2e ?? 'asks',
  },
  {
    tool: 'mail__list_events',
    name: 'list_events',
    title: 'Appointments',
    answer: answers.mail__list_events ?? 'runs',
  },
];
const held = () => {
  let release: () => void = () => undefined;
  const until = new Promise<void>((resolve) => {
    release = resolve;
  });
  return {
    until,
    release: () =>
      act(async () => {
        release();
        await until;
      }),
  };
};

const openPage = async () => {
  const view = draw({ surface: 'governance', page: 'mcp' });
  fireEvent.click(await row('mail'));
  await screen.findByText('Aura asks you first');
  return view;
};
const card = (name: string) => {
  const found = screen.getByText(name).closest('details');
  if (found === null) throw new Error(`"${name}" does not open`);
  return found;
};
const select = (name: string) => screen.getByRole('combobox', { name });
const saved = (name: string) =>
  waitFor(() => {
    expect(select(name)).not.toBeDisabled();
  });

beforeEach(() => {
  servePhone(true);
  answers = {};
  sent = [];
  onWrite = save;
  fetchConnectorTools.mockReset().mockImplementation(() => Promise.resolve(list()));
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init: RequestInit) => {
      const body = JSON.parse(init.body as string) as { tool: string; policy?: string };
      sent.push({ method: init.method ?? '', url, body });
      const wanted = { ask: 'asks', deny: 'forbidden' } as const;
      const status = await onWrite(
        body.tool,
        body.policy === undefined ? 'runs' : wanted[body.policy as 'ask' | 'deny'],
      );
      return new Response('{}', { status });
    }),
  );
});

afterEach(async () => {
  vi.unstubAllGlobals();
  await act(() => i18n.changeLanguage('en'));
});

describe('the choice on a connector’s tool', () => {
  it('is on every row, shows what Aura does now, and is explained once', async () => {
    await openPage();
    expect([SEND, DELETE, LIST].map(shownOption)).toEqual([
      'Asks first',
      'Asks first',
      'On her own',
    ]);
    expect(await optionNames(SEND)).toEqual(['Asks first', 'On her own', 'Never']);
    expect(
      screen.getAllByText(
        'Scheduled work follows what you approved when you set it up. The choice is only about you.',
      ),
    ).toHaveLength(1);
  });

  it.each([
    ['On her own', SEND, 'POST', '/allow', { tool: 'mail__send_message' }],
    ['Never', DELETE, 'PUT', '', { tool: 'mail__delete_cut_1f2e', action: '', policy: 'deny' }],
    ['Asks first', LIST, 'PUT', '', { tool: 'mail__list_events', action: '', policy: 'ask' }],
  ])(
    '"%s" is saved at once, under the registered name',
    async (option, name, method, path, body) => {
      await openPage();
      await chooseOption(name, option);
      await saved(name);
      expect(shownOption(name)).toBe(option);
      expect(sent).toEqual([{ method, url: `/api/approvals/policies${path}`, body }]);
      expect(screen.queryByRole('alert')).toBeNull();
      expect(screen.queryByRole('dialog')).toBeNull();
    },
  );

  it('moves the row to the card of its new answer at once, with the numbers and the focus', async () => {
    await openPage();
    await chooseOption(SEND, 'On her own');
    await saved(SEND);
    const alone = card('Aura does it alone');
    expect(within(alone).getByText('Send a message')).toBeTruthy();
    expect(within(alone).getByText('2')).toBeTruthy();
    expect(within(card('Aura asks you first')).getByText('1')).toBeTruthy();
    expect(within(card('Aura asks you first')).queryByText('Send a message')).toBeNull();
    expect(document.activeElement).toBe(alone.querySelector('summary'));
    alone.open = true;
    await chooseOption(SEND, 'Never');
    await saved(SEND);
    const forbidden = card('Forbidden by you');
    expect(within(forbidden).getByText('Send a message')).toBeTruthy();
    expect(document.activeElement).toBe(forbidden.querySelector('summary'));
    forbidden.open = true;
    alone.open = true;
    await chooseOption(SEND, 'On her own');
    await saved(SEND);
    expect(document.activeElement).toBe(select(SEND));
  });

  it('shows what the server answers, not what was asked for', async () => {
    onWrite = () => Promise.resolve(200);
    await openPage();
    await chooseOption(SEND, 'On her own');
    await saved(SEND);
    expect(shownOption(SEND)).toBe('Asks first');
  });

  it('waits while it saves, and only that one', async () => {
    const write = held();
    onWrite = async (tool, wanted) => {
      await write.until;
      return save(tool, wanted);
    };
    await openPage();
    await chooseOption(SEND, 'On her own');
    expect(select(SEND)).toBeDisabled();
    expect(shownOption(SEND)).toBe('On her own');
    expect(select(DELETE)).not.toBeDisabled();
    await write.release();
    await saved(SEND);
    expect(shownOption(SEND)).toBe('On her own');
  });

  it('goes back and says so in its card when it is not saved, then can be tried again', async () => {
    onWrite = () => Promise.resolve(500);
    await openPage();
    await chooseOption(SEND, 'On her own');
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toBe('The choice was not saved. Try again.');
    expect(card('Aura asks you first').contains(alert)).toBe(true);
    expect(shownOption(SEND)).toBe('Asks first');
    expect(select(SEND)).not.toBeDisabled();
    onWrite = save;
    await chooseOption(SEND, 'On her own');
    await saved(SEND);
    expect(shownOption(SEND)).toBe('On her own');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  // The rule was cleared and the grant failed: "Never" would no longer be true.
  it('shows how things stand after a failure halfway', async () => {
    answers.mail__send_message = 'forbidden';
    onWrite = async (tool) => {
      await save(tool, 'asks');
      return 500;
    };
    await openPage();
    await chooseOption(SEND, 'On her own');
    const alert = await screen.findByRole('alert');
    expect(card('Aura asks you first').contains(alert)).toBe(true);
    expect(shownOption(SEND)).toBe('Asks first');
  });

  it('keeps two quick changes apart, whichever ends first', async () => {
    const first = held();
    const second = held();
    onWrite = async (tool, wanted) => {
      await (tool === 'mail__send_message' ? first : second).until;
      return save(tool, wanted);
    };
    await openPage();
    await chooseOption(SEND, 'On her own');
    await chooseOption(DELETE, 'Never');
    await second.release();
    await saved(DELETE);
    expect([shownOption(SEND), shownOption(DELETE)]).toEqual(['On her own', 'Never']);
    expect(select(SEND)).toBeDisabled();
    await first.release();
    await saved(SEND);
    expect([shownOption(SEND), shownOption(DELETE)]).toEqual(['On her own', 'Never']);
  });

  // The list read for the first change left before the second was saved, and comes back after it.
  it('is not undone by a list read before it', async () => {
    const late = held();
    await openPage();
    fetchConnectorTools.mockImplementationOnce(async () => {
      const then = list();
      await late.until;
      return then;
    });
    await chooseOption(SEND, 'On her own');
    await waitFor(() => {
      expect(fetchConnectorTools).toHaveBeenCalledTimes(2);
    });
    await chooseOption(DELETE, 'Never');
    await saved(DELETE);
    await late.release();
    await saved(SEND);
    expect([shownOption(SEND), shownOption(DELETE)]).toEqual(['On her own', 'Never']);
  });

  it('makes the permissions page read its lists again', async () => {
    const { client } = await openPage();
    const lists = [['approval-grants'], ['approval-policies']];
    for (const key of lists) client.setQueryData(key, []);
    await chooseOption(SEND, 'On her own');
    await saved(SEND);
    expect(lists.map((key) => client.getQueryState(key)?.isInvalidated)).toEqual([true, true]);
  });

  it('speaks Italian too', async () => {
    await openPage();
    await act(() => i18n.changeLanguage('it'));
    expect(await optionNames('Send a message: che cosa fa Aura')).toEqual([
      'Chiede prima',
      'Fa da sola',
      'Mai',
    ]);
    expect(
      screen.getByText(
        'Nei lavori programmati vale quello che hai approvato quando li hai creati. La scelta riguarda solo te.',
      ),
    ).toBeTruthy();
  });
});
