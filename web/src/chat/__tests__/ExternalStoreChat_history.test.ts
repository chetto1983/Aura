import { act, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { useThreadHistory, type ThreadHistoryArgs } from '../ExternalStoreChat_history';

function args(): ThreadHistoryArgs {
  return {
    threadId: '',
    runtimeRef: { current: null },
    usageThreadRef: { current: null },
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
