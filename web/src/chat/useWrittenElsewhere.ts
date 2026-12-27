import {
  useEffect,
  useLayoutEffect,
  useRef,
  type Dispatch,
  type RefObject,
  type SetStateAction,
} from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { fetchConversation } from '../conversations/useConversations';
import { clearRunNotices } from '../shell/clearNotices';
import { lastSeqOf } from './messageSeq';
import { fetchThreadHistory } from './threadHistory';
import { withHistory } from './workers/useWorkerReportRefresh';

/** How often an open chat asks for the turn written last, and how long an answer may take. */
const LOOK_EVERY_MS = 20_000;

interface WrittenElsewhereArgs {
  readonly threadId: string;
  /** The thread's own load is over. */
  readonly loaded: boolean;
  /** A turn runs, or an answer is on its way. */
  readonly busy: boolean;
  readonly messages: readonly ThreadMessageLike[];
  /** The last turn of the history on screen. The last turn a run reports is not one: it hides
   *  what was written while the run went on. */
  readonly historySeqRef: RefObject<number>;
  readonly historyRequestRef: RefObject<number>;
  readonly setMessages: Dispatch<SetStateAction<ThreadMessageLike[]>>;
}

/** Shows what a scheduled run writes in the open conversation, and closes the notices of its runs
 *  once the chat holds all that the server does. It asks only while the page is in front. */
export function useWrittenElsewhere({
  threadId,
  loaded,
  busy,
  messages,
  historySeqRef,
  historyRequestRef,
  setMessages,
}: WrittenElsewhereArgs) {
  const now = useRef({ busy, messages });
  useLayoutEffect(() => {
    now.current = { busy, messages };
  }, [busy, messages]);

  useEffect(() => {
    if (threadId === '' || !loaded) return undefined;
    historySeqRef.current = lastSeqOf(now.current.messages);
    /** The last turn already asked for: the chat does not draw every one. */
    let asked = 0;
    let cameInFront = true;
    let look = new AbortController();
    let next: ReturnType<typeof setTimeout> | undefined;

    /** Whether the chat now shows all that was written. */
    const catchUp = async (signal: AbortSignal): Promise<boolean> => {
      const request = historyRequestRef.current;
      const shown = now.current;
      // On a branch the person went back to: the history would take them to the one written last.
      if (shown.busy || lastSeqOf(shown.messages) < historySeqRef.current) return false;
      const { last_seq: last = 0, live_run_id: live } = await fetchConversation(threadId, signal);
      const untouched = () =>
        !signal.aborted && request === historyRequestRef.current && shown === now.current;
      if (!untouched()) return false;
      if (last <= Math.max(historySeqRef.current, asked)) return true;
      if (live) return false;
      const history = await fetchThreadHistory(threadId, signal);
      if (!untouched()) return false;
      asked = last;
      historySeqRef.current = lastSeqOf(history);
      setMessages((previous) => withHistory(previous, history));
      return true;
    };

    const lookNow = () => {
      look.abort();
      clearTimeout(next);
      if (document.visibilityState !== 'visible') return;
      next = setTimeout(lookNow, LOOK_EVERY_MS);
      look = new AbortController();
      catchUp(look.signal)
        .then((caughtUp) => {
          if (!caughtUp || !cameInFront) return undefined;
          cameInFront = false;
          return clearRunNotices(threadId);
        })
        // The next look tries again.
        .catch(() => undefined);
    };
    const turned = () => {
      cameInFront = true;
      lookNow();
    };
    lookNow();
    document.addEventListener('visibilitychange', turned);
    return () => {
      look.abort();
      clearTimeout(next);
      document.removeEventListener('visibilitychange', turned);
    };
  }, [threadId, loaded, historySeqRef, historyRequestRef, setMessages]);
}
