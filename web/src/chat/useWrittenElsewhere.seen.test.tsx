import { act, renderHook } from '@testing-library/react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { jsonResponse, messagesSnapshotResponse } from './__tests__/chatTestHarness';
import { useWrittenElsewhere } from './useWrittenElsewhere';

// What the person has had on screen, as the server is told it: the dot of the chat, here and on their
// other devices, goes by it.

const LOOK = 20_000;
let last: number;
let live: string | undefined;
let visibility: DocumentVisibilityState;
let onShown: ReturnType<typeof vi.fn<(seq: number) => Promise<void>>>;

const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));
const told = () => onShown.mock.calls.map(([seq]) => seq);

function turnTo(to: DocumentVisibilityState) {
  visibility = to;
  act(() => {
    document.dispatchEvent(new Event('visibilitychange'));
  });
}

/** A chat whose history is on screen up to `seq`. */
function shown(seq: number, busy = false) {
  const messages: ThreadMessageLike[] = [
    { role: 'assistant', content: 'x', metadata: { custom: { backendSeq: seq } } },
  ];
  return {
    threadId: 'c-1',
    loaded: true,
    busy,
    messages,
    historySeqRef: { current: 0 },
    historyRequestRef: { current: 1 },
    setMessages: vi.fn(),
    onShown,
    onLook: () => undefined,
  };
}

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true });
  last = 2;
  live = undefined;
  visibility = 'visible';
  onShown = vi.fn(() => Promise.resolve());
  vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        url.startsWith('/threads/')
          ? messagesSnapshotResponse(
              Array.from({ length: last }, (_, i) => ({
                id: `msg-${String(i + 1)}`,
                parentId: i === 0 ? null : `msg-${String(i)}`,
                role: 'assistant' as const,
                content: 'x',
              })),
            )
          : jsonResponse({
              ID: 'c-1',
              last_seq: last,
              ...(live === undefined ? {} : { live_run_id: live }),
            }),
      ),
    ),
  );
});

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

it('is told once, when the chat opens, and again for a result it then shows', async () => {
  const chat = shown(2);
  const { rerender } = renderHook(useWrittenElsewhere, { initialProps: chat });
  await pass(50);
  expect(told()).toEqual([2]);
  await pass(2 * LOOK);
  expect(told()).toEqual([2]);

  last = 3;
  await pass(LOOK);
  expect(told()).toEqual([2, 3]);
  rerender({ ...chat, messages: shown(3).messages });
  await pass(LOOK);
  expect(told()).toEqual([2, 3]);
});

it('is not told by a page that is hidden, until it is in front', async () => {
  visibility = 'hidden';
  renderHook(useWrittenElsewhere, { initialProps: shown(2) });
  await pass(3 * LOOK);
  expect(told()).toEqual([]);
  turnTo('visible');
  await pass(50);
  expect(told()).toEqual([2]);
});

it('is not told of a result another run still hides', async () => {
  live = 'run-elsewhere';
  last = 3;
  renderHook(useWrittenElsewhere, { initialProps: shown(2) });
  await pass(LOOK);
  expect(told()).toEqual([]);
});

// The person reads an answer and goes to another chat: that chat has no dot for what they read.
it('is told of an answer as soon as it is over', async () => {
  const chat = shown(2);
  const { rerender } = renderHook(useWrittenElsewhere, { initialProps: chat });
  await pass(50);
  rerender({ ...chat, busy: true });
  last = 4;
  await pass(3 * LOOK);
  expect(told()).toEqual([2]);
  rerender({ ...chat, messages: shown(4).messages });
  await pass(1100);
  expect(told()).toEqual([2, 4]);
});

it('is told of it as soon when a look was on its way at the end', async () => {
  const chat = shown(2);
  const { rerender } = renderHook(useWrittenElsewhere, { initialProps: chat });
  await pass(50);
  let give: () => void = () => undefined;
  const answer = fetch;
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      vi.stubGlobal('fetch', answer);
      const reply = await answer(url);
      await new Promise<void>((resolve) => {
        give = resolve;
      });
      return reply;
    }),
  );
  await pass(LOOK);
  rerender({ ...chat, busy: true });
  last = 4;
  rerender({ ...chat, messages: shown(4).messages });
  give();
  await pass(1100);
  expect(told()).toEqual([2, 4]);
});

it('is told again after a word that did not arrive', async () => {
  onShown.mockRejectedValueOnce(new Error('offline'));
  renderHook(useWrittenElsewhere, { initialProps: shown(2) });
  await pass(50);
  expect(told()).toEqual([2]);
  await pass(LOOK);
  expect(told()).toEqual([2, 2]);
  await pass(LOOK);
  expect(told()).toEqual([2, 2]);
});
