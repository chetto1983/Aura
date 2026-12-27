import { act, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useThreadHistory, type ThreadHistoryArgs } from '../ExternalStoreChat_history';

function args(): ThreadHistoryArgs {
  return {
    threadId: '',
    mainChat: false,
    runtimeRef: { current: null },
    usageThreadRef: { current: null },
    madeThreadRef: { current: null },
    isRunningRef: { current: false },
    abortRef: { current: null },
    activeRunIdRef: { current: null },
    historyRequestRef: { current: 0 },
    historyAbortRef: { current: null },
    setIsRunning: vi.fn(),
    setMessages: vi.fn(),
    usageLifecycle: { clear: vi.fn() },
    loadErrorText: 'failed',
  };
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('useThreadHistory', () => {
  // The lab VM, 2026-12-22: a mail card in a new chat opened 121 px past its top, because the
  // thread waited for a history nobody was going to load.
  it('is ready when a new chat takes its id while its first run streams', async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    const initial = args();
    const { result, rerender } = renderHook((props: ThreadHistoryArgs) => useThreadHistory(props), {
      initialProps: initial,
    });
    await act(() => Promise.resolve());

    // What beginRun does before the parent hands the new id down.
    initial.usageThreadRef.current = 'conv-new';
    initial.isRunningRef.current = true;
    rerender({ ...initial, threadId: 'conv-new' });
    await act(() => Promise.resolve());

    expect(result.current.historyReadiness).toEqual({ threadId: 'conv-new', status: 'ready' });
    expect(fetchMock).not.toHaveBeenCalled();
  });
  it('is ready when a send drops the history still loading', async () => {
    let signal: AbortSignal | undefined;
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        signal = init?.signal ?? undefined;
        return new Promise((_resolve, reject) => {
          signal?.addEventListener('abort', () => {
            reject(new DOMException('aborted', 'AbortError'));
          });
        });
      }),
    );
    const initial = { ...args(), threadId: 'conv-a' };
    const { result } = renderHook(() => useThreadHistory(initial));
    await act(() => Promise.resolve());
    expect(result.current.historyReadiness.status).toBe('loading');

    // What beginRun does to a load in flight.
    await act(async () => {
      initial.historyRequestRef.current += 1;
      initial.historyAbortRef.current?.abort();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });

    expect(signal?.aborted).toBe(true);
    expect(initial.setMessages).not.toHaveBeenCalledWith([expect.anything()]);
    expect(result.current.historyReadiness).toEqual({ threadId: 'conv-a', status: 'ready' });
  });

  it('leaves the new thread loading when the old load is dropped by a switch', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(
        (_url: string, init?: RequestInit) =>
          new Promise((_resolve, reject) => {
            init?.signal?.addEventListener('abort', () => {
              reject(new DOMException('aborted', 'AbortError'));
            });
          }),
      ),
    );
    const initial = { ...args(), threadId: 'conv-a' };
    const { result, rerender } = renderHook((props: ThreadHistoryArgs) => useThreadHistory(props), {
      initialProps: initial,
    });
    rerender({ ...initial, threadId: 'conv-b' });
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    expect(result.current.historyReadiness).toEqual({ threadId: 'conv-b', status: 'loading' });
  });

  it('reads the history once whatever language the cockpit turns to', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(new Response('{"messages":[]}')));
    vi.stubGlobal('fetch', fetchMock);
    const initial = { ...args(), threadId: 'conv-a' };
    const { result, rerender } = renderHook((props: ThreadHistoryArgs) => useThreadHistory(props), {
      initialProps: initial,
    });
    await act(() => new Promise((resolve) => setTimeout(resolve, 0)));
    expect(result.current.historyReadiness.status).toBe('ready');
    fetchMock.mockClear();

    rerender({ ...initial, loadErrorText: 'non riuscito' });
    await act(() => new Promise((resolve) => setTimeout(resolve, 0)));
    expect(fetchMock).not.toHaveBeenCalled();
    expect(result.current.historyReadiness.status).toBe('ready');
  });

  // The composer is locked while a card waits, and the cards wait for the history.
  it('gives up on a history read that never ends, and says so', async () => {
    vi.useFakeTimers();
    vi.stubGlobal(
      'fetch',
      vi.fn(
        (_url: string, init?: RequestInit) =>
          new Promise((_resolve, reject) => {
            init?.signal?.addEventListener('abort', () => {
              reject(init.signal?.reason as Error);
            });
          }),
      ),
    );
    const initial = { ...args(), threadId: 'conv-a' };
    const { result } = renderHook(() => useThreadHistory(initial));
    await act(() => Promise.resolve());
    expect(result.current.historyReadiness.status).toBe('loading');

    await act(() => vi.advanceTimersByTimeAsync(29_999));
    expect(result.current.historyReadiness.status).toBe('loading');
    await act(() => vi.advanceTimersByTimeAsync(1));
    expect(result.current.historyReadiness).toEqual({ threadId: 'conv-a', status: 'error' });
    expect(initial.setMessages).toHaveBeenLastCalledWith([
      expect.objectContaining({ content: [{ type: 'text', text: 'failed' }] }),
    ]);
    expect(vi.getTimerCount()).toBe(0);
  });

  // Safari before 17.4 and Chrome before 116.
  it('loads a thread in a browser without AbortSignal.any, and leaves no timer behind', async () => {
    vi.useFakeTimers();
    vi.stubGlobal('AbortSignal', { timeout: AbortSignal.timeout.bind(AbortSignal) });
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{"messages":[]}'))),
    );
    const initial = { ...args(), threadId: 'conv-a' };
    const { result } = renderHook(() => useThreadHistory(initial));
    await act(() => vi.advanceTimersByTimeAsync(0));
    expect(result.current.historyReadiness).toEqual({ threadId: 'conv-a', status: 'ready' });
    expect(vi.getTimerCount()).toBe(0);
  });

  // A draft answered in A, with B opened and A opened again before the reply: A's own load is the
  // only read that brings its other branches.
  it('an answer that comes while its thread loads again waits for every branch of it', async () => {
    const reads: ((response: Response) => void)[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        url.startsWith('/threads/')
          ? new Promise<Response>((resolve) => reads.push(resolve))
          : Promise.resolve(new Response('[]')),
      ),
    );
    const turn = (id: string, parentId: string | null, role: string) => ({
      id,
      parentId,
      role,
      content: id,
    });
    const branched = JSON.stringify({
      type: 'MESSAGES_SNAPSHOT',
      messages: [
        turn('msg-1', null, 'user'),
        turn('msg-2', 'msg-1', 'assistant'),
        turn('msg-3', 'msg-1', 'assistant'),
      ],
    });
    const imported = vi.fn();
    const initial: ThreadHistoryArgs = {
      ...args(),
      threadId: 'conv-a',
      runtimeRef: { current: { thread: { import: imported } } },
    };
    const { result } = renderHook(() => useThreadHistory(initial));
    await act(() => Promise.resolve());

    const follow = vi.fn(() => Promise.resolve());
    let answered: Promise<void> | undefined;
    act(() => {
      answered = result.current.afterAnswer('conv-a', follow);
    });
    await act(async () => {
      reads[0]?.(new Response(branched));
      await answered;
    });
    expect(imported).toHaveBeenCalledTimes(1);
    const [{ messages }] = imported.mock.calls[0] as [{ messages: unknown[] }];
    expect(messages).toHaveLength(3);
    expect(follow).toHaveBeenCalledTimes(1);
    expect(imported.mock.invocationCallOrder[0]).toBeLessThan(
      follow.mock.invocationCallOrder[0] ?? 0,
    );
    // The load may be older than the answer, so one more read follows it.
    await act(() => Promise.resolve());
    expect(reads).toHaveLength(2);
  });

  // A worker's approval can be answered while the conversation's own run still streams: a history
  // laid over that reply would take it off the screen.
  it('an answer reads no history while a run streams, nor once a later answer came, nor for another thread', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(new Response('{"messages":[]}')));
    vi.stubGlobal('fetch', fetchMock);
    const initial = { ...args(), threadId: 'conv-a' };
    const { result } = renderHook(() => useThreadHistory(initial));
    await act(() => new Promise((resolve) => setTimeout(resolve, 0)));
    expect(result.current.historyReadiness.status).not.toBe('loading');
    fetchMock.mockClear();

    initial.isRunningRef.current = true;
    await act(() => result.current.afterAnswer('conv-a', () => Promise.resolve()));
    expect(fetchMock).not.toHaveBeenCalled();

    initial.isRunningRef.current = false;
    await act(() =>
      result.current.afterAnswer('conv-a', async () => {
        initial.historyRequestRef.current += 1;
        await Promise.resolve();
      }),
    );
    expect(fetchMock).not.toHaveBeenCalled();

    const follow = vi.fn(() => Promise.resolve());
    await act(() => result.current.afterAnswer('conv-b', follow));
    expect(follow).not.toHaveBeenCalled();
    expect(fetchMock).not.toHaveBeenCalled();

    await act(() => result.current.afterAnswer('conv-a', follow));
    expect(fetchMock).toHaveBeenCalled();
  });
});
