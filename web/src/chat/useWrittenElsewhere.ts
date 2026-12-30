import {
  useEffect,
  useLayoutEffect,
  useRef,
  type Dispatch,
  type RefObject,
  type SetStateAction,
} from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { fetchConversation, type Conversation } from '../conversations/useConversations';
import { clearRunNotices } from '../shell/clearNotices';
import { HISTORY_READ_MS } from './ExternalStoreChat_history';
import { lastSeqOf } from './messageSeq';
import { fetchThreadHistory } from './threadHistory';
import { showHistory } from './workers/useWorkerReportRefresh';

/** How long an open chat waits, after one look at the turn written last, before the next. */
const LOOK_EVERY_MS = 20_000;

/** And after an answer: the person may be about to leave the chat they have just read. */
const LOOK_AFTER_ANSWER_MS = 1000;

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
  /** Told the last turn of the chat, each time it is a new one on a page in front. */
  readonly onShown: (seq: number) => Promise<void>;
  /** Told what each look read of the conversation. */
  readonly onLook: (conversation: Conversation) => void;
}

/** Shows what a scheduled run writes in the open conversation. Once the chat holds all that the
 *  server does, it says so (`onShown`) and closes the notices of its runs. A result the person wrote
 *  past shows before their message, where the server put it: a turn of this page never moves the mark
 *  of what was read. It asks only while the page is in front, one look at a time. */
export function useWrittenElsewhere({
  threadId,
  loaded,
  busy,
  messages,
  historySeqRef,
  historyRequestRef,
  setMessages,
  onShown,
  onLook,
}: WrittenElsewhereArgs) {
  const now = useRef({ busy, messages });
  const answered = useRef<() => void>(() => undefined);
  useLayoutEffect(() => {
    now.current = { busy, messages };
  }, [busy, messages]);

  useEffect(() => {
    if (threadId === '' || !loaded) return undefined;
    historySeqRef.current = lastSeqOf(now.current.messages);
    /** The last turn already asked for: the chat does not draw every one. */
    let asked = 0;
    /** The last turn `onShown` was told. */
    let told = 0;
    let cameInFront = true;
    /** An answer ended during the look on its way. */
    let ended = false;
    /** The look on its way. */
    let look: AbortController | undefined;
    let next: ReturnType<typeof setTimeout> | undefined;

    /** The turn written last, once the chat shows all that was written. */
    const catchUp = async (signal: AbortSignal): Promise<number | undefined> => {
      const request = historyRequestRef.current;
      const shown = now.current;
      // On a branch the person went back to: the history would take them to the one written last.
      if (shown.busy || lastSeqOf(shown.messages) < historySeqRef.current) return undefined;
      const conversation = await fetchConversation(threadId, signal);
      const { last_seq: last = 0, live_run_id: live } = conversation;
      const untouched = () =>
        !signal.aborted && request === historyRequestRef.current && shown === now.current;
      if (!untouched()) return undefined;
      onLook(conversation);
      if (last <= Math.max(historySeqRef.current, asked)) return last;
      if (live) return undefined;
      const history = await fetchThreadHistory(threadId, signal);
      if (!untouched()) return undefined;
      asked = last;
      historySeqRef.current = lastSeqOf(history);
      showHistory(setMessages, history);
      return last;
    };

    const caughtUp = async (last: number | undefined) => {
      if (last === undefined) return;
      if (cameInFront) {
        cameInFront = false;
        await clearRunNotices(threadId);
      }
      if (last <= told) return;
      await onShown(last);
      told = last;
    };

    const stop = () => {
      look?.abort();
      look = undefined;
      clearTimeout(next);
    };
    const lookNow = () => {
      const current = new AbortController();
      look = current;
      // A request that hangs would leave this look on its way, and none would follow it.
      const late = setTimeout(() => {
        current.abort();
      }, HISTORY_READ_MS);
      catchUp(current.signal)
        .then(caughtUp)
        // The next look tries again.
        .catch(() => undefined)
        .finally(() => {
          clearTimeout(late);
          if (look !== current) return;
          look = undefined;
          next = setTimeout(lookNow, ended ? LOOK_AFTER_ANSWER_MS : LOOK_EVERY_MS);
          ended = false;
        });
    };
    const turned = () => {
      stop();
      cameInFront = true;
      if (document.visibilityState === 'visible') lookNow();
    };
    answered.current = () => {
      if (document.visibilityState !== 'visible') return;
      ended = look !== undefined;
      if (ended) return;
      clearTimeout(next);
      next = setTimeout(lookNow, LOOK_AFTER_ANSWER_MS);
    };
    turned();
    document.addEventListener('visibilitychange', turned);
    return () => {
      answered.current = () => undefined;
      stop();
      document.removeEventListener('visibilitychange', turned);
    };
  }, [threadId, loaded, historySeqRef, historyRequestRef, setMessages, onShown, onLook]);

  useEffect(() => {
    if (!busy) answered.current();
  }, [busy]);
}
