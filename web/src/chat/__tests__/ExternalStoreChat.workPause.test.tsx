import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import type { Approval } from '../../approvals/useApprovals';
import { ExternalStoreChat } from '../ExternalStoreChat';
import { approvalsFetch, row } from './approvalChatHarness';
import { sendPrompt, sseBody } from './chatTestHarness';
import { asked, call, end, FINISHED, PAUSED, round, rows, say, start } from './workHarness';

// A turn's line through a pause, in the whole chat: what the person answers in this tab, after a
// reload or before the history came, and Stop. Nothing here refreshes the history at a run's end,
// as when that request fails: the line has to be right without it.

type Raw = Record<string, unknown>;

beforeEach(async () => {
  await i18n.changeLanguage('en');
  vi.stubGlobal('CSS', { escape: (value: string) => value });
});

afterEach(() => {
  vi.unstubAllGlobals();
});

const approval = (id: string): Approval => ({
  ...row(`gate-${id}`, `Approve ${id}?`),
  kind: 'approval',
  tool_call_id: id,
});
/** ask_user names no call (internal/agui/approvals_api.go). */
const question = row('ask', 'Which one?');

function stream(frames: readonly object[], open = false): Response {
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(new TextEncoder().encode(sseBody(frames as Raw[])));
      if (!open) controller.close();
    },
  });
  return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
}

/** The chat of c-1 over a server with this history, these approvals and these runs in turn. */
function chat(options: {
  readonly history?: readonly Raw[];
  readonly pending?: readonly Approval[];
  readonly runs?: readonly (() => Response)[];
  /** The approvals are listed only from the first run's end. */
  readonly afterRun?: boolean;
}) {
  const { history = [], pending = [], runs = [], afterRun = false } = options;
  const server = approvalsFetch(
    pending,
    [],
    [{ id: 'msg-0', role: 'user', content: 'go' }, ...history],
  ) as unknown as typeof fetch;
  let listed = !afterRun;
  let ran = 0;
  const posted: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      if (init?.method === 'POST') posted.push(input);
      const run = input === '/agent/run' ? runs[ran] : undefined;
      if (run !== undefined) {
        ran += 1;
        return Promise.resolve(run());
      }
      if (input === '/api/approvals' && !listed)
        return Promise.resolve(new Response('[]', { status: 200 }));
      return server(input, init);
    }),
  );
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const tree = (threadId: string) => (
    <QueryClientProvider client={client}>
      <ExternalStoreChat threadId={threadId} />
    </QueryClientProvider>
  );
  const view = render(tree('c-1'));
  return {
    posted,
    show: (threadId: string) => {
      view.rerender(tree(threadId));
    },
    list: () => {
      listed = true;
      return act(() => client.invalidateQueries());
    },
  };
}

const lineOf = () => screen.getByTestId('work-line').querySelector('button')?.textContent;
const waiting = async () => {
  await waitFor(() => {
    expect(lineOf()).toBe('Paused · waiting for you');
  });
};
const becomes = async (text: string) => {
  await waitFor(() => {
    expect(lineOf()).toBe(text);
  });
};

/** Presses a control once it takes an answer: a line's do after its first 600 ms. */
async function press(role: string, name: string) {
  await waitFor(() => {
    expect(screen.getByRole<HTMLButtonElement>(role, { name }).disabled).toBe(false);
  });
  fireEvent.click(screen.getByRole(role, { name }));
}
async function accept() {
  await press('option', 'Yes');
  await press('button', 'Answer');
}

describe('after a reload while the thread waits', () => {
  it('approved: one step of the line, from waiting to done, and the line stays open', async () => {
    chat({
      history: round(1, [{ id: 'a' }, asked('b')]),
      pending: [approval('b')],
      runs: [() => stream([...start('b', 'board', 3000), ...end('b', 4000), FINISHED])],
    });
    await waiting();
    fireEvent.click(screen.getByRole('button', { name: /waiting for you/ }));
    await accept();
    await becomes('2 steps');
    expect(rows()).toHaveLength(2);
    expect(screen.getByRole('button', { name: '2 steps' }).getAttribute('aria-expanded')).toBe(
      'true',
    );
  });

  it('two calls answered in turn: waits until the last, then counts the refused one', async () => {
    chat({
      history: round(1, [{ id: 'a' }, asked('b'), asked('c')]),
      pending: [approval('b'), approval('c')],
      runs: [() => stream([...call('b', 'board', 3000, 4000), ...say('t', 'Done.'), FINISHED])],
    });
    await waiting();
    await accept();
    await screen.findByText('1 of 2');
    expect(lineOf()).toBe('Paused · waiting for you');
    await press('button', 'Decline');
    await becomes('3 steps · 1 refused');
  });

  it('refused: the run goes on and the line ends', async () => {
    chat({
      history: round(1, [{ id: 'a' }, asked('b')]),
      pending: [approval('b')],
      runs: [() => stream([...say('t', 'All right.'), FINISHED])],
    });
    await waiting();
    await press('button', 'Decline');
    await screen.findByText('All right.');
    expect(lineOf()).toBe('2 steps · 1 refused');
  });

  it('cancelled: no run follows, and the call reads as not run', async () => {
    const { posted } = chat({
      history: round(1, [{ id: 'a' }, asked('b')]),
      pending: [approval('b')],
    });
    await waiting();
    await press('button', 'Cancel run');
    await becomes('2 steps · 1 not run');
    expect(posted).not.toContain('/agent/run');
  });

  it.each([
    ['answered', accept, [() => stream([...say('t', 'Noted.'), FINISHED])]],
    ['cancelled', () => press('button', 'Cancel run'), []],
  ])('a question %s leaves nothing waiting', async (_, act_, runs) => {
    chat({
      history: round(1, [
        { id: 'a' },
        { id: 'q', name: 'ask_user', marks: { awaitingInput: true }, result: null },
      ]),
      pending: [question],
      runs,
    });
    await waiting();
    await act_();
    await becomes('2 steps');
  });

  it('still waits after a look at another thread', async () => {
    const view = chat({
      history: round(1, [{ id: 'a' }, asked('b')]),
      pending: [approval('b')],
    });
    await waiting();
    view.show('c-2');
    await waitFor(() => {
      expect(screen.queryByTestId('work-line')).toBeNull();
    });
    view.show('c-1');
    await waiting();
  });

  // Call ids repeat across rounds: the call an older turn made with the same id was not refused.
  it('refused: an older call with the same id is left as it was', async () => {
    chat({
      history: [
        ...round(1, [{ id: 'b' }, { id: 'z' }]),
        { id: 'msg-9', role: 'user', content: 'again' },
        ...round(10, [{ id: 'a' }, asked('b')]),
      ],
      pending: [approval('b')],
      runs: [() => stream([...say('t', 'All right.'), FINISHED])],
    });
    await screen.findByRole('button', { name: /waiting for you/ });
    await press('button', 'Decline');
    await screen.findByText('All right.');
    expect(rows().map((r) => r.textContent.includes('Refused'))).toEqual([
      false,
      false,
      false,
      true,
    ]);
  });
});

describe('before the history brings the call asked about', () => {
  const paused = () =>
    stream([
      { type: 'RUN_STARTED', threadId: 'c-1', runId: 'r1' },
      ...call('a', 'web_search', 1000, 2000),
      ...call('c', 'web_search', 2000, 3000),
      PAUSED,
    ]);

  async function ask(options: Parameters<typeof chat>[0]) {
    const view = chat({ afterRun: true, ...options });
    await screen.findByText('go');
    sendPrompt('send it');
    await waiting();
    await view.list();
    return view;
  }

  it('cancelled: the line stops waiting', async () => {
    await ask({ pending: [approval('b')], runs: [paused] });
    await press('button', 'Cancel run');
    await becomes('Worked for 2 s · 2 steps');
  });

  it('refused: the line ends, and an older call with the same id is left as it was', async () => {
    await ask({
      history: round(1, [{ id: 'b' }]),
      pending: [approval('b')],
      runs: [paused, () => stream([...say('t', 'All right.'), FINISHED])],
    });
    await press('button', 'Decline');
    await screen.findByText('All right.');
    expect(lineOf()).toBe('2 steps');
    expect(screen.queryByText('Refused')).toBeNull();
  });
});

it('Stop ends the line, and the call it cut has no known result', async () => {
  const { posted } = chat({
    runs: [
      () =>
        stream(
          [
            { type: 'RUN_STARTED', threadId: 'c-1', runId: 'r1' },
            ...call('a', 'web_search', 1000, 2000),
            ...start('b', 'shell_exec', 2000),
          ],
          true,
        ),
    ],
  });
  await screen.findByText('go');
  sendPrompt('run it');
  await waitFor(() => {
    expect(lineOf()).toContain('Working');
  });
  fireEvent.click(screen.getByRole('button', { name: i18n.t('chat.composer.stopAria') }));
  await becomes('2 steps · 1 with no known result');
  expect(screen.queryByTestId('work-current')).toBeNull();
  expect(posted).toContain('/agent/runs/r1/cancel');
});
