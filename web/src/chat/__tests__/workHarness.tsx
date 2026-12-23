import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { render, screen, within } from '@testing-library/react';
import { vi } from 'vitest';
import { ToolCallReceiptsProvider } from '../../questions/ToolCallReceipts';
import type { ElicitationItem } from '../../questions/useThreadElicitations';
import { reduceFrame } from '../sseAdapter';
import type { AguiFrame } from '../sseAdapter_frames';
import { newAssistantTurn, toThreadMessage } from '../sseAdapter_parts';
import { snapshotToThreadMessages } from '../sseAdapter_snapshot';
import { createWorkOpenStore, WorkOpenContext, type WorkOpenStore } from '../workOpen';
import { WorkThread, type Thread } from './WorkThread';

// A turn's work through the real reducer and the real runtime. The frames are the translator's
// (internal/agui/translator.go): a call asked about sends none, its siblings all have their result
// before the run stops, a held call ends without a start, and reasoning opens with its first text.

export function setup(
  first: Thread,
  receipts: readonly ElicitationItem[] = [],
  container: HTMLElement = document.body.appendChild(document.createElement('div')),
) {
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
          <WorkThread {...thread} />
        </WorkOpenContext>
      </ToolCallReceiptsProvider>
    </QueryClientProvider>
  );
  const view = render(tree(first), { container });
  return {
    store,
    show: (thread: Thread) => {
      view.rerender(tree(thread));
    },
  };
}

export const user: ThreadMessageLike = {
  id: 'u',
  role: 'user',
  content: [{ type: 'text', text: 'go' }],
};

/** A live run after `before`: each step feeds frames to the real reducer and gives the thread. */
export function liveRun(before: readonly ThreadMessageLike[] = [user], id = 'live') {
  const state = newAssistantTurn(id);
  return (...frames: object[]): Thread => {
    for (const frame of frames) reduceFrame(state, frame as AguiFrame);
    return {
      messages: [...before, toThreadMessage(state)],
      running: state.status?.type === 'running',
    };
  };
}

export const start = (id: string, name: string, timestamp: number, args = '{"query":"q"}') => [
  { type: 'TOOL_CALL_START', toolCallId: id, toolCallName: name, timestamp },
  { type: 'TOOL_CALL_ARGS', toolCallId: id, delta: args, timestamp },
];
export const end = (id: string, timestamp: number, outcome?: 'error' | 'refused' | 'held') => [
  { type: 'TOOL_CALL_END', toolCallId: id, timestamp },
  { type: 'TOOL_CALL_RESULT', messageId: `r-${id}`, toolCallId: id, content: 'ok', timestamp },
  ...(outcome === undefined
    ? []
    : [{ type: 'CUSTOM', name: 'aura.tool_outcome', value: { tool_call_id: id, outcome } }]),
];
export const call = (id: string, name: string, from: number, to: number) => [
  ...start(id, name, from),
  ...end(id, to),
];
export const think = (id: string, text: string, from: number, to: number) => [
  { type: 'REASONING_START', messageId: id, timestamp: from },
  { type: 'REASONING_MESSAGE_START', messageId: id, timestamp: from },
  { type: 'REASONING_MESSAGE_CONTENT', messageId: id, delta: text, timestamp: from },
  { type: 'REASONING_MESSAGE_END', messageId: id, timestamp: to },
  { type: 'REASONING_END', messageId: id, timestamp: to },
];
export const say = (id: string, text: string) => [
  { type: 'TEXT_MESSAGE_START', messageId: id },
  { type: 'TEXT_MESSAGE_CONTENT', messageId: id, delta: text },
  { type: 'TEXT_MESSAGE_END', messageId: id },
];
export const FINISHED = { type: 'RUN_FINISHED', outcome: { type: 'success' } };
export const PAUSED = {
  type: 'RUN_FINISHED',
  outcome: { type: 'interrupt', interrupts: [{ id: 'b', toolCallId: 'b' }] },
};

type Raw = Record<string, unknown>;

/** The history's form of a model call: its tool calls, and a result for each that has one. A
 *  call's own marks (awaitingInput, parked) go in `marks`, its outcome in `result`. */
export interface Made {
  readonly id: string;
  readonly name?: string;
  readonly marks?: Raw;
  readonly result?: Raw | null;
}
export const round = (seq: number, made: readonly Made[], message: Raw = {}): Raw[] => [
  {
    id: `msg-${String(seq)}`,
    role: 'assistant',
    toolCalls: made.map(({ id, name = 'web_search', marks }) => ({
      id,
      type: 'function',
      function: { name, arguments: '{"query":"q"}' },
      ...marks,
    })),
    ...message,
  },
  ...made.flatMap(({ id, result = {} }, i) =>
    result === null
      ? []
      : [
          {
            id: `msg-${String(seq + 1 + i)}`,
            role: 'tool',
            toolCallId: id,
            content: 'ok',
            ...result,
          },
        ],
  ),
];
export const asked = (id: string, name = 'mail__send_message'): Made => ({
  id,
  name,
  marks: { awaitingInput: true, parked: true },
  result: null,
});
/** A message whose draft or schedule the person reviews in a card of its own: it waits with no
 *  record of a parked call (internal/agent/llm_agent_message_draft.go). */
export const withheld = (id: string): Made => ({
  id,
  name: 'whatsapp__send_message',
  marks: { awaitingInput: true },
  result: null,
});
export const history = (...rounds: readonly Raw[]) =>
  snapshotToThreadMessages({
    type: 'MESSAGES_SNAPSHOT',
    messages: [{ id: 'msg-0', role: 'user', content: 'go' }, ...rounds],
  });
export const answer = (over: Raw = {}): Raw => ({
  id: 'msg-90',
  role: 'assistant',
  content: 'Answer.',
  ...over,
});

/** The value, or a failed test naming what was missing. */
export function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('expected a value');
  return value;
}

export const line = () => screen.getByTestId('work-line');
export const lineButton = () => within(line()).getByRole('button');
export const lineText = () => lineButton().textContent;
export const steps = () => screen.getByTestId('work-steps');
export const rows = () => screen.queryAllByTestId('tool-row');
export const rowButton = (row: HTMLElement | undefined) => must(row?.querySelector('button'));
