import {
  useCallback,
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
  type Dispatch,
  type SetStateAction,
} from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { HISTORY_READ_MS } from './ExternalStoreChat_history';
import { fetchEarlierHistory, putOnScreen, shownPart, watchShownPart } from './threadHistory';

export interface EarlierHistory {
  /** The chat has turns before the first on screen. */
  readonly earlier: boolean;
  readonly loading: boolean;
  readonly failed: boolean;
  /** The turn a search hit asks for is not on screen yet, and is on its way. */
  readonly reaching: boolean;
  /** Puts the part before the first turn above it. One at a time. */
  readonly load: () => void;
}

export function useEarlierHistory({
  threadId,
  ready,
  openAtSeq,
  setMessages,
}: {
  readonly threadId: string;
  /** The thread's own load is over. */
  readonly ready: boolean;
  /** The turn a search hit opens the thread on. */
  readonly openAtSeq: number | undefined;
  readonly setMessages: Dispatch<SetStateAction<ThreadMessageLike[]>>;
}): EarlierHistory {
  const part = useSyncExternalStore(watchShownPart, shownPart);
  const first = ready && part.threadId === threadId && part.earlier ? part.firstSeq : undefined;
  const earlier = first !== undefined;
  const target = earlier && openAtSeq !== undefined && openAtSeq < first ? openAtSeq : undefined;
  const [last, setLast] = useState({ threadId, status: 'idle' });
  const status = last.threadId === threadId ? last.status : 'idle';
  const request = useRef<AbortController | null>(null);

  const load = useCallback(() => {
    if (!earlier || request.current !== null) return;
    const controller = new AbortController();
    request.current = controller;
    setLast({ threadId, status: 'loading' });
    const settle = (now: 'idle' | 'failed') => {
      if (request.current !== controller) return;
      request.current = null;
      setLast({ threadId, status: now });
    };
    const late = setTimeout(() => {
      settle('failed');
      controller.abort();
    }, HISTORY_READ_MS);
    fetchEarlierHistory(threadId, target, controller.signal)
      .then((above) => {
        putOnScreen(above);
        setMessages((shown) => [...above, ...shown]);
        settle('idle');
      })
      .catch(() => {
        settle('failed');
      })
      .finally(() => {
        clearTimeout(late);
      });
  }, [earlier, target, threadId, setMessages]);

  useEffect(
    () => () => {
      if (request.current === null) return;
      request.current.abort();
      request.current = null;
      setLast({ threadId, status: 'idle' });
    },
    [threadId],
  );
  const reaching = target !== undefined && status !== 'failed';
  useEffect(() => {
    if (reaching) load();
  }, [reaching, load]);

  return { earlier, loading: status === 'loading', failed: status === 'failed', reaching, load };
}
