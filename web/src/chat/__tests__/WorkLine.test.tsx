import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import {
  AssistantRuntimeProvider,
  ThreadPrimitive,
  useExternalStoreRuntime,
  type ThreadMessageLike,
} from '@assistant-ui/react';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { ToolCallReceiptsProvider } from '../../questions/ToolCallReceipts';
import type { ElicitationItem } from '../../questions/useThreadElicitations';
import { AssistantMessage } from '../ExternalStoreChat_messages';
import { reduceFrame } from '../sseAdapter';
import type { AguiFrame } from '../sseAdapter_frames';
import { newAssistantTurn, toThreadMessage } from '../sseAdapter_parts';
import { snapshotToThreadMessages } from '../sseAdapter_snapshot';
import { createWorkOpenStore, WorkOpenContext, type WorkOpenStore } from '../workOpen';

// A turn's work through the real reducer and the real runtime: the runtime drops a reasoning part
// until it has text, so the run's first part is not the same from frame to frame.

interface Thread {
  readonly messages: readonly ThreadMessageLike[];
  readonly running?: boolean;
}

function Chat({ messages, running = false }: Thread) {
  const runtime = useExternalStoreRuntime<ThreadMessageLike>({
    messages,
    isRunning: running,
    convertMessage: (message) => message,
    onNew: () => Promise.resolve(),
  });
  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <ThreadPrimitive.Root>
        <ThreadPrimitive.Messages>
          {({ message }) =>
            message.role === 'user' ? null : <AssistantMessage conversationId="c" />
          }
        </ThreadPrimitive.Messages>
      </ThreadPrimitive.Root>
    </AssistantRuntimeProvider>
  );
}

function setup(first: Thread, receipts: readonly ElicitationItem[] = []) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const store: WorkOpenStore = createWorkOpenStore();
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response('[]', { status: 200 }))),
  );
  const tree = (thread: Thread) => (
    <QueryClientProvider client={client}>
      <ToolCallReceiptsProvider receipts={receipts}>
        <WorkOpenContext value={store}>
          <Chat {...thread} />
        </WorkOpenContext>
      </ToolCallReceiptsProvider>
    </QueryClientProvider>
  );
  const view = render(tree(first));
  return {
    store,
    show: (thread: Thread) => {
      view.rerender(tree(thread));
    },
  };
}

const user: ThreadMessageLike = { id: 'u', role: 'user', content: [{ type: 'text', text: 'go' }] };

/** A live run: each step feeds frames to the real reducer and gives the thread as it then is. */
function liveRun(id = 'live') {
  const state = newAssistantTurn(id);
  return (...frames: object[]): Thread => {
    for (const frame of frames) reduceFrame(state, frame as AguiFrame);
    return {
      messages: [user, toThreadMessage(state)],
      running: state.status?.type === 'running',
    };
  };
}

const start = (id: string, name: string, timestamp: number, args = '') => [
  { type: 'TOOL_CALL_START', toolCallId: id, toolCallName: name, timestamp },
  ...(args === '' ? [] : [{ type: 'TOOL_CALL_ARGS', toolCallId: id, delta: args }]),
];
const end = (id: string, timestamp: number) => [
  { type: 'TOOL_CALL_END', toolCallId: id, timestamp },
  { type: 'TOOL_CALL_RESULT', toolCallId: id, content: 'ok', timestamp },
];
const call = (id: string, name: string, from: number, to: number) => [
  ...start(id, name, from, '{"query":"q"}'),
  ...end(id, to),
];
const outcome = (id: string, value: string) => ({
  type: 'CUSTOM',
  name: 'aura.tool_outcome',
  value: { tool_call_id: id, outcome: value },
});
const FINISHED = { type: 'RUN_FINISHED' };

/** The value, or a failed test naming what was missing. */
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('expected a value');
  return value;
}

const line = () => screen.getByTestId('work-line');
const lineButton = () => within(line()).getByRole('button');
const lineText = () => lineButton().textContent;
const steps = () => screen.getByTestId('work-steps');
const rows = () => screen.queryAllByTestId('tool-row');
const rowButton = (row: HTMLElement) => must(row.querySelector('button'));

/** A replayed turn: one assistant message per model call, as the server snapshot draws it. */
function history(calls: readonly (Record<string, unknown> & { id: string })[]) {
  return snapshotToThreadMessages({
    type: 'MESSAGES_SNAPSHOT',
    messages: [
      { id: 'msg-0', role: 'user', content: 'go' },
      ...calls.flatMap(({ id, name = 'web_search', ...result }, i) => [
        {
          id: `msg-${String(2 * i + 1)}`,
          role: 'assistant',
          content: '',
          toolCalls: [{ id, type: 'function', function: { name, arguments: '{"query":"q"}' } }],
        },
        {
          id: `msg-${String(2 * i + 2)}`,
          role: 'tool',
          toolCallId: id,
          content: 'ok',
          ...result,
        },
      ]),
      { id: 'msg-99', role: 'assistant', content: 'Answer.' },
    ],
  });
}

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("a turn's work", () => {
  it('closed by default, with steps, duration and every outcome that is not a success', () => {
    const run = liveRun();
    const thread = run(
      ...call('a', 'web_search', 1000, 2000),
      ...call('b', 'web_fetch', 2000, 3000),
      outcome('b', 'error'),
      ...call('c', 'shell_exec', 3000, 4000),
      ...start('d', 'shell_exec', 4000),
      ...call('e', 'web_search', 5000, 6000),
      outcome('e', 'refused'),
      ...call('f', 'web_search', 6000, 21000),
      FINISHED,
    );
    setup(thread);

    expect(lineText()).toBe(
      'Worked for 20 s · 6 steps · 1 failed · 1 with no known result · 1 refused',
    );
    expect(lineButton().getAttribute('aria-expanded')).toBe('false');
    expect(steps().hidden).toBe(true);
    expect(screen.getByText('1 failed').className).toContain('text-danger');
    expect(screen.getByText('1 with no known result').className).toContain('text-warning');
    expect(screen.getByText('1 refused').className).toContain('text-text-muted');
  });

  it('says a call held behind a parked one as not run', () => {
    const run = liveRun();
    setup(
      run(...call('a', 'board', 1, 2), ...call('b', 'board', 2, 3), outcome('b', 'held'), FINISHED),
    );
    expect(lineText()).toContain('1 not run');
  });

  it('while running shows the current step under it, by its label and argument', () => {
    const run = liveRun();
    const view = setup(run(...start('a', 'web_search', Date.now())));
    expect(screen.queryByTestId('work-line')).toBeNull();

    view.show(run(...end('a', Date.now()), ...start('b', 'web_fetch', Date.now())));
    expect(lineText()).toContain('Working');
    expect(screen.getByTestId('work-current').textContent).toBe('Page read');

    view.show(run({ type: 'TOOL_CALL_ARGS', toolCallId: 'b', delta: '{"url":"example.com/a"}' }));
    expect(screen.getByTestId('work-current').textContent).toBe('Page read: example.com/a');
    fireEvent.click(lineButton());
    expect(screen.queryByTestId('work-current')).toBeNull();
  });

  it('a single step draws its row and no line', () => {
    const run = liveRun();
    setup(run(...call('a', 'web_search', 1, 2), FINISHED));
    expect(rows()).toHaveLength(1);
    expect(screen.queryByTestId('work-line')).toBeNull();
    expect(steps().hidden).toBe(false);
  });

  it('stays open, and so does an opened row, as steps arrive and when it finishes', () => {
    const run = liveRun();
    // An empty reasoning part is in the reducer's list and not in the runtime's.
    const view = setup(
      run(
        { type: 'REASONING_MESSAGE_START', messageId: 'r', timestamp: 1000 },
        ...start('a', 'web_search', 2000),
      ),
    );
    fireEvent.click(rowButton(must(rows()[0])));

    view.show(run({ type: 'REASONING_MESSAGE_CONTENT', messageId: 'r', delta: 'think' }));
    expect(rowButton(must(rows()[0])).getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(lineButton());

    view.show(run(...end('a', 3000), ...start('b', 'web_fetch', 3000)));
    expect(lineButton().getAttribute('aria-expanded')).toBe('true');
    expect(rowButton(must(rows()[0])).getAttribute('aria-expanded')).toBe('true');
    expect(rowButton(must(rows()[1])).getAttribute('aria-expanded')).toBe('false');

    view.show(run(...end('b', 4000), FINISHED));
    expect(lineButton().getAttribute('aria-expanded')).toBe('true');
    expect(rowButton(must(rows()[0])).getAttribute('aria-expanded')).toBe('true');

    // The history draws one message per model call: same line, same open row.
    view.show({ messages: history([{ id: 'a' }, { id: 'b', name: 'web_fetch' }]) });
    expect(screen.getAllByTestId('work-line')).toHaveLength(1);
    expect(lineButton().getAttribute('aria-expanded')).toBe('true');
    expect(rowButton(must(rows()[0])).getAttribute('aria-expanded')).toBe('true');
  });

  it('keeps the row a person opened when a second step brings the line', () => {
    const run = liveRun();
    const view = setup(run(...start('a', 'web_search', 1000)));
    const first = must(rows()[0]);
    fireEvent.click(rowButton(first));

    view.show(run(...end('a', 2000), ...start('b', 'web_fetch', 2000)));
    expect(rows()[0]).toBe(first);
    expect(rowButton(first).getAttribute('aria-expanded')).toBe('true');
    expect(lineButton().getAttribute('aria-expanded')).toBe('false');
  });

  it('history says the steps without a duration', () => {
    setup({ messages: history([{ id: 'a' }, { id: 'b' }, { id: 'c' }]) });
    expect(lineText()).toBe('3 steps');
    fireEvent.click(lineButton());
    expect(rows()).toHaveLength(3);
  });

  it('a sent mail with no recorded result is on the closed line after a reload', () => {
    setup({
      messages: history([
        { id: 'a' },
        { id: 'b', name: 'mail__send_message', isError: true, outcomeUnknown: true },
      ]),
    });
    expect(lineText()).toBe('2 steps · 1 with no known result');
  });

  it('form receipts stay visible while closed', () => {
    const receipt: ElicitationItem = {
      question: {
        run_id: 'run-1',
        id: 'q',
        server: 'calendar',
        tool: 'pick',
        tool_call_id: 'b',
        message: 'Which calendar?',
        fields: [],
        deadline: '2026-12-23T13:20:00Z',
      },
      outcome: 'accepted',
    };
    setup({ messages: history([{ id: 'a' }, { id: 'b' }]) }, [receipt]);
    expect(steps().hidden).toBe(true);
    const run = screen.getByTestId('work-run');
    expect(within(run).getByText('Which calendar?')).toBeTruthy();
    expect(steps().contains(within(run).getByText('Which calendar?'))).toBe(false);
  });

  it('goes from waiting to working to done without closing', () => {
    const run = liveRun();
    const parked = run(
      ...call('a', 'web_search', 1000, 2000),
      ...start('b', 'mail__send_message', 2000),
      { type: 'RUN_FINISHED', outcome: { type: 'interrupt' } },
    );
    const view = setup(parked);
    expect(lineText()).toBe('Paused · waiting for you');
    fireEvent.click(lineButton());

    // Approved: the continuation replays the call in a message of its own, and the tab keeps
    // the parked one as it was.
    const asked = must(parked.messages[0]);
    const turn = must(parked.messages[1]);
    const resumed = liveRun('resumed');
    const next = resumed(...start('b', 'mail__send_message', 3000));
    view.show({ messages: [asked, turn, must(next.messages[1])], running: true });
    expect(rows()).toHaveLength(2);
    expect(lineText()).toContain('Working');
    expect(lineButton().getAttribute('aria-expanded')).toBe('true');

    const done = resumed(...end('b', 4000), FINISHED);
    view.show({ messages: [asked, turn, must(done.messages[1])] });
    expect(rows()).toHaveLength(2);
    expect(lineText()).toBe('Worked for 3 s · 2 steps');
    expect(lineButton().getAttribute('aria-expanded')).toBe('true');
  });

  it('keeps the name of a parked call whose replay brings a result alone', () => {
    const run = liveRun();
    const parked = run(
      ...call('a', 'web_search', 1000, 2000),
      ...start('b', 'mail__send_message', 2000),
      { type: 'RUN_FINISHED', outcome: { type: 'interrupt' } },
    );
    const resumed = liveRun('resumed')(...end('b', 3000), FINISHED);
    setup({ messages: [...parked.messages, must(resumed.messages[1])] });
    expect(lineText()).toBe('Worked for 2 s · 2 steps');
    expect(rows()[1]?.textContent).toContain('mail__send_message');
  });

  it('says waiting from the history too', () => {
    setup({
      messages: snapshotToThreadMessages({
        type: 'MESSAGES_SNAPSHOT',
        messages: [
          { id: 'msg-0', role: 'user', content: 'go' },
          {
            id: 'msg-1',
            role: 'assistant',
            content: '',
            toolCalls: [
              { id: 'a', function: { name: 'web_search', arguments: '{}' } },
              { id: 'b', function: { name: 'x__send', arguments: '{}' }, awaitingInput: true },
            ],
          },
          { id: 'msg-2', role: 'tool', toolCallId: 'a', content: 'ok' },
        ],
      }),
    });
    expect(lineText()).toBe('Paused · waiting for you');
  });

  it('answer text splits the work in two lines, and a delivered file stays in the thread', () => {
    const run = liveRun();
    setup(
      run(
        ...call('a', 'web_search', 1, 2),
        ...call('b', 'web_search', 2, 3),
        { type: 'TEXT_MESSAGE_CONTENT', messageId: 't', delta: 'Halfway.' },
        ...call('c', 'send_file', 3, 4),
        {
          type: 'CUSTOM',
          name: 'aura.display',
          value: {
            type: 'local_artifact',
            tool_call_id: 'c',
            artifact: { filename: 'report.xlsx', asset_id: 'as-1' },
          },
        },
        ...call('d', 'web_search', 4, 5),
        ...call('e', 'web_search', 5, 6),
        FINISHED,
      ),
    );
    expect(screen.getAllByTestId('work-line')).toHaveLength(2);
    expect(screen.getByText('report.xlsx')).toBeTruthy();
  });

  it('a turn of 40 steps is one line', () => {
    setup({ messages: history(Array.from({ length: 40 }, (_, i) => ({ id: `c${String(i)}` }))) });
    expect(screen.getAllByTestId('work-line')).toHaveLength(1);
    expect(lineText()).toBe('40 steps');
    expect(document.querySelectorAll('[data-message-role="assistant"].hidden')).toHaveLength(39);
  });

  it('a call id that comes back in another turn or round opens neither twin', () => {
    const first = history([{ id: 'x' }, { id: 'x' }]);
    const second = history([{ id: 'x' }, { id: 'y' }]).map((m) => ({
      ...m,
      id: `2-${m.id ?? ''}`,
    }));
    setup({ messages: [...first, ...second] });
    const [one, two] = screen.getAllByTestId('work-line');
    fireEvent.click(within(must(one)).getByRole('button'));
    expect(within(must(two)).getByRole('button').getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(rowButton(must(rows()[0])));
    expect(rows().map((row) => rowButton(row).getAttribute('aria-expanded'))).toEqual([
      'true',
      'false',
      'false',
      'false',
    ]);
  });

  it('a cleared store closes what another branch or thread would inherit', () => {
    const view = setup({ messages: history([{ id: 'a' }, { id: 'b' }]) });
    fireEvent.click(lineButton());
    act(() => {
      view.store.clear();
    });
    expect(lineButton().getAttribute('aria-expanded')).toBe('false');
  });
});
