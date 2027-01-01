import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import i18n from '../../i18n/i18n';
import { ActivityPanel } from '../../activity/ActivityPanel';
import { mail } from '../../approvals/__tests__/approvalCardHarness';
import type { Approval } from '../../approvals/useApprovals';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { approvalsFetch, renderChat } from './approvalChatHarness';
import { deferred, STOP, stopButton, stopped } from './stopChatHarness';

// The side panel beside an open chat (c-1): whose approval is answered there decides who goes on,
// the thread or the server, and never both.

vi.mock('../../admin/useAdmin', () => ({ useCapabilities: () => ({ isAdmin: false }) }));

const here = (token: string, subject: string): Approval => ({
  ...mail(token, subject),
  conversation_id: 'c-1',
});
const elsewhere: Approval = { ...mail('m-b', 'Altrove'), conversation_id: 'c-2' };
const history = [
  {
    id: 'm',
    role: 'assistant',
    toolCalls: ['m-1', 'm-2'].map((id) => ({
      id,
      type: 'function',
      function: { name: 'mail__send_message', arguments: '{}' },
      awaitingInput: true,
    })),
  },
];

function open(rows: readonly Approval[]) {
  const runs: RequestInit[] = [];
  const server = approvalsFetch(rows, runs, history);
  vi.stubGlobal('fetch', server);
  renderChat(
    <MemoryRouter>
      <div data-testid="panel">
        <ActivityPanel onClose={vi.fn()} onOpenBoard={vi.fn()} />
      </div>
      <div data-testid="chat">
        <ExternalStoreChat threadId="c-1" />
      </div>
    </MemoryRouter>,
  );
  const tab = screen.getByRole('tab', { name: /^Approvals/ });
  fireEvent.mouseDown(tab, { button: 0 });
  const answers = () =>
    server.mock.calls
      .filter(([url]) => String(url).endsWith('/resolve'))
      .map(([, init]) => JSON.parse((init as RequestInit).body as string) as object);
  return { runs, answers };
}

const panel = () => within(screen.getByTestId('panel'));
const chat = () => within(screen.getByTestId('chat'));

async function answerInPanel(subject: string) {
  fireEvent.click(await panel().findByRole('button', { name: new RegExp(subject) }));
  const send = () => panel().getByRole<HTMLButtonElement>('button', { name: 'Send' });
  await waitFor(() => {
    expect(send().disabled).toBe(false);
  });
  send().focus();
  fireEvent.click(send());
  await waitFor(() => {
    expect(panel().queryByRole('button', { name: new RegExp(subject) })).toBeNull();
  });
}

beforeEach(async () => {
  await i18n.changeLanguage('en');
  vi.stubGlobal('CSS', { escape: (value: string) => value });
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe('an approval answered in the panel beside a chat', () => {
  it('of that chat: the thread goes on by itself, once', async () => {
    const { runs, answers } = open([here('m-1', 'Offerta')]);
    await chat().findByRole('form');
    await answerInPanel('Offerta');
    await waitFor(() => {
      expect(runs).toHaveLength(1);
    });
    expect(JSON.parse(runs[0]?.body as string)).toEqual({ threadId: 'c-1', messages: [] });
    expect(answers()).toEqual([
      { action: 'accept', content: 'gateway_scope:once:mail__send_message' },
    ]);
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(runs).toHaveLength(1);
    // The composer is free again, and the person is still in the panel.
    expect(screen.getByTestId('panel')).toContainElement(document.activeElement as HTMLElement);
  });

  it('of that chat, with another waiting: its line closes on what was decided', async () => {
    const { runs } = open([here('m-1', 'Offerta'), here('m-2', 'Gita')]);
    await chat().findByRole('form');
    await answerInPanel('Offerta');
    expect(await chat().findByText(i18n.t('approval.message.held'))).toBeInTheDocument();
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(runs).toHaveLength(0);
    expect(screen.getByTestId('panel')).toContainElement(document.activeElement as HTMLElement);
  });

  it('of that chat, stopped before the reply: the panel does not call it sent', async () => {
    const { runs } = open([here('m-1', 'Offerta')]);
    const server = fetch;
    const reply = deferred<undefined>();
    const stops: string[] = [];
    vi.stubGlobal('fetch', async (url: string, init?: RequestInit) => {
      if (url.endsWith('/resolve')) await reply.promise;
      if (!url.endsWith('/stop')) return server(url, init);
      stops.push(url);
      return stopped();
    });
    await chat().findByRole('form');
    fireEvent.click(await panel().findByRole('button', { name: /Offerta/ }));
    const send = await panel().findByRole<HTMLButtonElement>('button', { name: 'Send' });
    await waitFor(() => {
      expect(send.disabled).toBe(false);
    });
    fireEvent.click(send);
    fireEvent.click(await stopButton());
    reply.settle(undefined);
    await waitFor(() => {
      expect(stops).toEqual([STOP]);
      expect(panel().queryByRole('button', { name: /Offerta/ })).toBeNull();
    });
    expect(chat().queryAllByText('Approved')).toEqual([]);
    expect(runs).toHaveLength(0);
  });

  it('of another: the server is asked to go on, and this chat does not move', async () => {
    const { runs, answers } = open([here('m-1', 'Offerta'), elsewhere]);
    await chat().findByRole('form');
    await answerInPanel('Altrove');
    expect(answers()).toMatchObject([{ action: 'accept', continue: true }]);
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(runs).toHaveLength(0);
    expect(chat().getByRole('form')).toBeInTheDocument();
  });
});
