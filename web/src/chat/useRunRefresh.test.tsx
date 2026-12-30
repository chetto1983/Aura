import { act, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ThreadMessageLike } from '@assistant-ui/react';
import type { SetStateAction } from 'react';
import { useRunRefresh } from './useRunRefresh';
import type { CoordinatorRunStatus } from './workers/workerStream';

let coordinator: CoordinatorRunStatus | undefined;
vi.mock('./workers/useWorkerStatuses', () => ({
  useWorkerStatuses: () => ({ statuses: new Map(), coordinator }),
}));

type SetMessages = (value: SetStateAction<ThreadMessageLike[]>) => void;

const photo = {
  id: 'asset-photo',
  thread_id: 'conv',
  status: 'complete',
  modality: 'image',
  file_name: 'generated.png',
  mime_type: 'image/png',
  declared_size_bytes: 4,
  size_bytes: 4,
};

function json(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

afterEach(() => {
  vi.unstubAllGlobals();
});

const history = (content: string) =>
  json({ type: 'MESSAGES_SNAPSHOT', messages: [{ id: 'msg-1', role: 'assistant', content }] });

function refresh(isRunning = false) {
  const setMessages = vi.fn<SetMessages>();
  const onRun = vi.fn<(threadId: string) => void>();
  const historyRequestRef = { current: 1 };
  const view = renderHook(
    (props: { isRunning: boolean }) => {
      useRunRefresh({ threadId: 'conv', historyRequestRef, setMessages, onRun, ...props });
    },
    { initialProps: { isRunning } },
  );
  return {
    setMessages,
    onRun,
    historyRequestRef,
    says: (next: CoordinatorRunStatus, running = false) => {
      coordinator = next;
      view.rerender({ isRunning: running });
    },
  };
}

beforeEach(() => {
  coordinator = undefined;
});

describe('a run this page did not start', () => {
  it('is found when it starts, and its turns are read once when it ends', async () => {
    const read = vi.fn(() => Promise.resolve(history('99')));
    vi.stubGlobal('fetch', read);
    const { onRun, setMessages, says } = refresh();
    expect(onRun).not.toHaveBeenCalled();
    expect(read).not.toHaveBeenCalled();
    says({ run_id: 'run-1', status: 'running' });
    expect(onRun).toHaveBeenCalledExactlyOnceWith('conv');
    await waitFor(() => {
      expect(setMessages).toHaveBeenCalledTimes(1);
    });
    says({ run_id: 'run-1', status: 'finished' });
    await waitFor(() => {
      expect(setMessages).toHaveBeenCalledTimes(2);
    });
    says({ run_id: 'run-1', status: 'finished' });
    expect(onRun).toHaveBeenCalledTimes(2);
    expect(setMessages).toHaveBeenCalledTimes(2);
  });

  it('waits until the stream on screen settles', async () => {
    const read = vi.fn(() => Promise.resolve(history('99')));
    vi.stubGlobal('fetch', read);
    const { setMessages, says } = refresh(true);
    says({ run_id: 'run-1', status: 'finished' }, true);
    expect(read).not.toHaveBeenCalled();
    says({ run_id: 'run-1', status: 'finished' });
    await waitFor(() => {
      expect(setMessages).toHaveBeenCalledTimes(1);
    });
  });

  it('does not replace a newer send with a late snapshot', async () => {
    let resolve: (value: Response) => void = () => undefined;
    vi.stubGlobal(
      'fetch',
      vi.fn(
        () =>
          new Promise<Response>((done) => {
            resolve = done;
          }),
      ),
    );
    const { setMessages, historyRequestRef, says } = refresh();
    says({ run_id: 'run-1', status: 'finished' });
    historyRequestRef.current += 1;
    await act(async () => {
      resolve(history('99'));
      await new Promise((settled) => setTimeout(settled, 20));
    });
    expect(setMessages).not.toHaveBeenCalled();
  });

  // The history replaces the visible thread with the server's. Measured on the lab VM 2026-10-27: the
  // card of a photo sent with an earlier turn vanished at that refresh and came back only on a page
  // reload, because the snapshot names the turn's files by id alone.
  it('keeps the files a user turn was sent with', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.startsWith('/api/assets?thread_id=conv')
            ? json([photo])
            : json({
                type: 'MESSAGES_SNAPSHOT',
                messages: [
                  {
                    id: 'msg-1',
                    role: 'user',
                    content: 'Modifica la foto allegata',
                    attachmentIds: ['asset-photo'],
                  },
                ],
              }),
        ),
      ),
    );
    const { setMessages, says } = refresh();
    says({ run_id: 'run-1', status: 'finished' });
    await waitFor(() => {
      expect(setMessages).toHaveBeenCalledTimes(1);
    });
    const update = setMessages.mock.calls[0]?.[0];
    if (typeof update !== 'function') throw new Error('expected a guarded snapshot update');
    const [turn] = update([]);
    expect(turn?.metadata?.custom).toMatchObject({ attachments: [{ id: 'asset-photo' }] });
  });
});
