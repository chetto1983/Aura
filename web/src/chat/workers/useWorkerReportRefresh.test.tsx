import { act, renderHook, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { ThreadMessageLike } from '@assistant-ui/react';
import type { SetStateAction } from 'react';
import { fetchThreadHistory } from '../threadHistory';
import { preserveMessageIDs, useWorkerReportRefresh } from './useWorkerReportRefresh';

let reported = true;
let coordinator: { run_id: string; status: 'running' | 'finished' } | undefined;
vi.mock('./useWorkerStatuses', () => ({
  useWorkerStatuses: () => ({
    statuses: new Map([['w1', { child_id: 'w1', reported }]]),
    coordinator,
  }),
}));
vi.mock('../threadHistory', async (original) => ({
  ...(await original<object>()),
  fetchThreadHistory: vi.fn(),
}));
const messages: ThreadMessageLike[] = [
  { role: 'assistant', content: [{ type: 'text', text: 'Worker result: 99' }] },
];

describe('worker report refresh', () => {
  beforeEach(() => {
    reported = true;
    coordinator = undefined;
    vi.mocked(fetchThreadHistory).mockReset().mockResolvedValue(messages);
  });
  it('discovers a coordinator continuation and refreshes its completed synthesis once', async () => {
    const onCoordinatorRun = vi.fn<(threadId: string) => void>();
    const setMessages = vi.fn<(value: SetStateAction<ThreadMessageLike[]>) => void>();
    const options = {
      threadId: 'conv',
      isRunning: false,
      historyRequestRef: { current: 1 },
      setMessages,
      onCoordinatorRun,
    };
    const view = renderHook(() => {
      useWorkerReportRefresh(options);
    });
    await waitFor(() => {
      expect(setMessages).toHaveBeenCalledTimes(1);
    });
    coordinator = { run_id: 'continuation-1', status: 'running' };
    view.rerender();
    await waitFor(() => {
      expect(onCoordinatorRun).toHaveBeenCalledWith('conv');
    });
    coordinator = { run_id: 'continuation-1', status: 'finished' };
    view.rerender();
    await waitFor(() => {
      expect(onCoordinatorRun).toHaveBeenCalledTimes(2);
    });
    await waitFor(() => {
      expect(setMessages).toHaveBeenCalledTimes(3);
    });
    view.rerender();
    expect(onCoordinatorRun).toHaveBeenCalledTimes(2);
  });
  it('refreshes after report persistence, not merely model completion', async () => {
    reported = false;
    const setMessages = vi.fn<(value: SetStateAction<ThreadMessageLike[]>) => void>();
    const options = {
      threadId: 'conv',
      isRunning: false,
      historyRequestRef: { current: 1 },
      setMessages,
    };
    const view = renderHook(() => {
      useWorkerReportRefresh(options);
    });
    expect(fetchThreadHistory).not.toHaveBeenCalled();
    reported = true;
    view.rerender();
    await waitFor(() => {
      expect(setMessages).toHaveBeenCalledTimes(1);
    });
    const update = setMessages.mock.calls[0]?.[0];
    if (typeof update !== 'function') throw new Error('expected a guarded snapshot update');
    expect(update([])).toEqual(messages);
    view.rerender();
    expect(fetchThreadHistory).toHaveBeenCalledTimes(1);
  });
  it('waits until the parent stream settles', async () => {
    const options = {
      threadId: 'conv',
      isRunning: true,
      historyRequestRef: { current: 1 },
      setMessages: vi.fn<(value: SetStateAction<ThreadMessageLike[]>) => void>(),
    };
    const view = renderHook(
      (props) => {
        useWorkerReportRefresh(props);
      },
      { initialProps: options },
    );
    expect(fetchThreadHistory).not.toHaveBeenCalled();
    view.rerender({ ...options, isRunning: false });
    await waitFor(() => {
      expect(options.setMessages).toHaveBeenCalledTimes(1);
    });
    const update = options.setMessages.mock.calls[0]?.[0];
    if (typeof update !== 'function') throw new Error('expected a guarded snapshot update');
    expect(update([])).toEqual(messages);
  });
  it('does not replace a newer send with a late snapshot', async () => {
    let resolve: ((value: ThreadMessageLike[]) => void) | undefined;
    vi.mocked(fetchThreadHistory).mockReturnValue(
      new Promise((done) => {
        resolve = done;
      }),
    );
    const generation = { current: 1 },
      setMessages = vi.fn();
    renderHook(() => {
      useWorkerReportRefresh({
        threadId: 'conv',
        isRunning: false,
        historyRequestRef: generation,
        setMessages,
      });
    });
    generation.current += 1;
    await act(async () => {
      resolve?.(messages);
      await Promise.resolve();
    });
    expect(setMessages).not.toHaveBeenCalled();
  });
});

it('preserves distinct live IDs for repeated prompts while appending a durable report', () => {
  const user = (id: string): ThreadMessageLike => ({
    id,
    role: 'user',
    content: 'repeat the work',
  });
  const assistant = (id: string): ThreadMessageLike => ({
    id,
    role: 'assistant',
    content: 'started',
  });
  const before = [user('live-a'), assistant('run-a'), user('live-b'), assistant('run-b')];
  const after = [
    user('msg-1'),
    assistant('msg-2'),
    user('msg-5'),
    assistant('msg-6'),
    assistant('report-9'),
  ];
  expect(preserveMessageIDs(before, after).map((message) => message.id)).toEqual([
    'live-a',
    'run-a',
    'live-b',
    'run-b',
    'report-9',
  ]);
});

// Measured on the lab VM 2026-12-27: one message stored in other words than the page showed gave every
// message a new id, and the first one of the chat showed "2 / 2".
it.each([
  [
    'a message written elsewhere follows',
    ['one', 'two', 'three'],
    ['live-one', 'live-two', 'msg-three'],
  ],
  ['the last one is stored in other words', ['one', 'deux'], ['live-one', 'msg-deux']],
  ['the first one already differs', ['un', 'two'], ['msg-un', 'msg-two']],
])('keeps the live ids up to where the history differs: %s', (_, stored, ids) => {
  const user = (prefix: string, content: string): ThreadMessageLike => ({
    id: `${prefix}-${content}`,
    role: 'user',
    content,
  });
  const before = ['one', 'two'].map((text) => user('live', text));
  const after = stored.map((text) => user('msg', text));
  expect(preserveMessageIDs(before, after).map((message) => message.id)).toEqual(ids);
});

// Measured on the lab VM 2026-11-27: after every answer to ask_user the reply showed "2 / 2".
// A resumed turn holds two assistant messages live (the paused call, then the resume), and the
// second one took its database id, so the runtime kept the live one as a sibling branch.
it('keeps the live id of every assistant message of a resumed turn', () => {
  const message = (id: string, role: 'user' | 'assistant'): ThreadMessageLike => ({
    id,
    role,
    content: id,
  });
  const before = [
    message('live-u', 'user'),
    message('paused', 'assistant'),
    message('resumed', 'assistant'),
  ];
  const after = [
    { ...message('msg-1', 'user'), content: 'live-u' },
    message('msg-2', 'assistant'),
    message('msg-4', 'assistant'),
  ];
  expect(preserveMessageIDs(before, after).map((m) => m.id)).toEqual([
    'live-u',
    'paused',
    'resumed',
  ]);
});

describe('messages that know their number', () => {
  const turn = (id: string, seq?: number, content = 'same words'): ThreadMessageLike => ({
    id,
    role: seq !== undefined && seq % 2 === 0 ? 'assistant' : 'user',
    content,
    ...(seq === undefined ? {} : { metadata: { custom: { backendSeq: seq } } }),
  });
  const stored = (...seqs: number[]) => seqs.map((seq) => turn(`msg-${String(seq)}`, seq));
  const ids = (before: ThreadMessageLike[], after: ThreadMessageLike[]) =>
    preserveMessageIDs(before, after).map(({ id }) => id);

  // The other device wrote 3 and 4, in the same words, before this one's 5 and 6.
  it('are found where they stand now, not where they stood', () => {
    expect(
      ids([...stored(1, 2), turn('mine', 5), turn('answer', 6)], stored(1, 2, 3, 4, 5, 6)),
    ).toEqual(['msg-1', 'msg-2', 'msg-3', 'msg-4', 'mine', 'answer']);
  });

  it('are found under earlier turns the page did not show', () => {
    expect(ids([turn('mine', 5), turn('answer', 6)], stored(3, 4, 5, 6))).toEqual([
      'msg-3',
      'msg-4',
      'mine',
      'answer',
    ]);
  });

  it('place the one after them that knows none, and find the thread again past other words', () => {
    const before = [turn('u', 1), turn('a', 2), turn('redirect', undefined, 'other'), turn('b', 6)];
    expect(ids(before, stored(1, 2, 5, 6))).toEqual(['u', 'a', 'msg-5', 'b']);
    const same = [turn('u', 1), turn('a', 2), turn('redirect')];
    expect(ids(same, stored(1, 2, 5, 6))).toEqual(['u', 'a', 'redirect', 'msg-6']);
  });

  it('stay when the answer a Stop took away is gone', () => {
    expect(
      ids([turn('u', 1), turn('a', 2), turn('v', 3), turn('gone', 4)], stored(1, 2, 3)),
    ).toEqual(['u', 'a', 'v']);
  });
});
