import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  useSyncExternalStore,
  type Dispatch,
  type RefObject,
  type SetStateAction,
} from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import type { ThreadOpenAt } from './ExternalStoreChat_props';
import { lastSeqOf } from './messageSeq';
import {
  fetchAfter,
  fetchBefore,
  fetchStretch,
  fetchThreadHistory,
  joined,
  letGoOfParts,
  putAboveEnd,
  reachesEnd,
  shownPart,
  watchShownPart,
  type Stretch,
} from './threadHistory';
import { usePartRead } from './usePartRead';
import { showHistory } from './workers/useWorkerReportRefresh';

/** One side of the chat on screen, when it goes on there. */
export interface MoreHistory {
  readonly there: boolean;
  readonly loading: boolean;
  readonly failed: boolean;
  /** Puts the next part on that side. One at a time. */
  readonly load: () => void;
}

export interface HistoryParts {
  /** The turns on screen in place of the chat's end, when an old message was opened. */
  readonly past: readonly ThreadMessageLike[] | undefined;
  /** The old message is not on screen yet, and is on its way. */
  readonly reaching: boolean;
  /** The message to open at: the search hit, until the person leaves it for the end. */
  readonly openAt: ThreadOpenAt | undefined;
  /** The reader went down from the past into a run that was going on. */
  readonly cameToRun: boolean;
  readonly earlier: MoreHistory;
  readonly later: MoreHistory;
  /** Shows the end of the chat, and no more than its last part once it holds too many. */
  readonly toEnd: () => void;
  /** The same from the past, with what was written meanwhile. */
  readonly backToLatest: () => void;
  /** Changes a message wherever the page holds it. */
  readonly setAll: (change: (messages: ThreadMessageLike[]) => ThreadMessageLike[]) => void;
}

interface Place {
  /** The search hit that has been dealt with. */
  readonly hit: ThreadOpenAt | undefined;
  readonly past: Stretch | undefined;
  readonly leftHit: boolean;
  readonly cameToRun: boolean;
}

const AT_END: Place = { hit: undefined, past: undefined, leftHit: false, cameToRun: false };

const holds = (stretch: Stretch, seq: number) => stretch.firstSeq <= seq && seq <= stretch.lastSeq;

/** What the page holds of the main chat: its end, which goes on living in `end`, and in place of it on
 *  screen the turns around an old message, until the reader goes back or reaches the end with them. */
export function useHistoryParts({
  threadId,
  ready,
  hit,
  isRunning,
  isRunningRef,
  end,
  historyRequestRef,
  historySeqRef,
  setMessages,
}: {
  readonly threadId: string;
  /** The thread's own load is over. */
  readonly ready: boolean;
  /** The turn a search hit opens the thread on. */
  readonly hit: ThreadOpenAt | undefined;
  readonly isRunning: boolean;
  readonly isRunningRef: RefObject<boolean>;
  readonly end: readonly ThreadMessageLike[];
  readonly historyRequestRef: RefObject<number>;
  readonly historySeqRef: RefObject<number>;
  readonly setMessages: Dispatch<SetStateAction<ThreadMessageLike[]>>;
}): HistoryParts {
  const part = useSyncExternalStore(watchShownPart, shownPart);
  const first = ready && part.threadId === threadId ? part.firstSeq : undefined;
  const [place, setPlace] = useState(AT_END);
  const past = first !== undefined && place.past?.threadId === threadId ? place.past : undefined;
  const earlier = past === undefined ? first !== undefined && part.earlier : past.earlier;

  const news = first !== undefined && hit !== place.hit;
  const kept = hit !== undefined && past !== undefined && holds(past, hit.seq) ? past : undefined;
  const wanted =
    news && hit !== undefined && part.earlier && hit.seq < first && kept === undefined
      ? hit
      : undefined;
  if (news && wanted === undefined) setPlace({ ...AT_END, hit, past: kept });
  else if (place.cameToRun && !isRunning) setPlace({ ...place, cameToRun: false });

  const readFor = `${threadId} ${String(hit?.nonce ?? '')}`;
  const up = usePartRead(readFor);
  const down = usePartRead(readFor);
  const { start: readUp, cancel: cancelUp } = up;
  const { start: readDown, cancel: cancelDown } = down;

  /** The past as the last read left it, which can be ahead of the one drawn. */
  const now = useRef(past);
  useLayoutEffect(() => {
    now.current = past;
  }, [past]);
  const put = useCallback(
    (next: Stretch) => {
      const cameToRun = now.current !== undefined && isRunningRef.current;
      const over = reachesEnd(next);
      now.current = over ? undefined : next;
      setPlace({ hit, past: now.current, leftHit: false, cameToRun: over && cameToRun });
      if (!over) return;
      const above = putAboveEnd(next);
      setMessages((messages) => [...above, ...messages]);
    },
    [hit, isRunningRef, setMessages],
  );

  const loadEarlier = useCallback(() => {
    if (wanted !== undefined) {
      readUp((signal) => fetchStretch(threadId, wanted.seq, signal), put);
    } else if (earlier) {
      const before = past?.firstSeq ?? first ?? 1;
      readUp(
        (signal) => fetchBefore(threadId, before, signal),
        (above) => {
          if (now.current !== undefined) {
            put(joined(above, now.current));
            return;
          }
          const more = putAboveEnd(above);
          setMessages((messages) => [...more, ...messages]);
        },
      );
    }
  }, [wanted, earlier, past, first, readUp, threadId, put, setMessages]);
  const loadLater = useCallback(() => {
    if (past === undefined) return;
    readDown(
      (signal) => fetchAfter(past, signal),
      (below) => {
        if (now.current !== undefined) put(joined(now.current, below));
      },
    );
  }, [past, readDown, put]);

  const setAll = useCallback<HistoryParts['setAll']>(
    (change) => {
      setMessages(change);
      if (now.current === undefined) return;
      const changed = { ...now.current, messages: change([...now.current.messages]) };
      now.current = changed;
      setPlace((here) => ({ ...here, past: changed }));
    },
    [setMessages],
  );

  const reaching = wanted !== undefined && !up.failed;
  useEffect(() => {
    if (reaching) loadEarlier();
  }, [reaching, loadEarlier]);

  const toEnd = () => {
    const begins = letGoOfParts(end);
    if (begins !== undefined)
      setMessages((messages) =>
        messages.slice(
          Math.max(
            0,
            messages.findIndex(({ id }) => id === begins),
          ),
        ),
      );
    else if (past === undefined && wanted === undefined) return;
    cancelUp();
    cancelDown();
    now.current = undefined;
    setPlace({ ...AT_END, hit, leftHit: true });
  };
  const backToLatest = () => {
    toEnd();
    if (isRunningRef.current) return;
    const request = historyRequestRef.current;
    void fetchThreadHistory(threadId)
      .then((history) => {
        if (request !== historyRequestRef.current || isRunningRef.current) return;
        historySeqRef.current = lastSeqOf(history);
        showHistory(setMessages, history);
      })
      .catch(() => undefined);
  };

  return {
    past: past?.messages,
    reaching,
    openAt: place.leftHit && hit === place.hit ? undefined : hit,
    cameToRun: place.cameToRun,
    earlier: { there: earlier, loading: up.loading, failed: up.failed, load: loadEarlier },
    later: {
      there: past !== undefined,
      loading: down.loading,
      failed: down.failed,
      load: loadLater,
    },
    toEnd,
    backToLatest,
    setAll,
  };
}
