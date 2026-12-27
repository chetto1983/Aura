import {
  useCallback,
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useRef,
  useState,
  type Dispatch,
  type RefObject,
  type SetStateAction,
} from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { assistantErrorMessage, isAbortSignalAborted } from './ExternalStoreChat_folds';
import { importThreadTree, type TreeImporter } from './ExternalStoreChat_tree';
import {
  fetchThreadHistory,
  fetchThreadHistoryTree,
  openHistory,
  putOnScreen,
} from './threadHistory';
import { showHistory } from './workers/useWorkerReportRefresh';

// ExternalStoreChat_history — the thread's history load, split out of ExternalStoreChat.tsx
// on touch (600-LOC cap, the _streams/_branches precedent) when the load came to import the
// conversation tree (spec 2026-10-27). A thread change detaches the run this tab was viewing,
// clears the list, and loads the new thread: every branch goes into the runtime, which hands
// the one on screen back through onImport.

/** How long a thread's history may take. The cards that wait for the person wait for it, with the
 *  composer locked, so a read that hangs has to end. */
export const HISTORY_READ_MS = 30_000;

/** Whether the thread is the main chat; the list says so, and may not have answered yet. */
export type MainChat = boolean | 'unknown';

export interface HistoryReadiness {
  readonly threadId: string;
  readonly status: 'loading' | 'ready' | 'error';
}

export interface ThreadHistoryArgs {
  readonly threadId: string;
  readonly mainChat: MainChat;
  /** The runtime's thread, set once the runtime exists (it is created after this hook). */
  readonly runtimeRef: RefObject<{ readonly thread: TreeImporter } | null>;
  readonly usageThreadRef: RefObject<string | null>;
  /** The chat a send of the empty page has just made. */
  readonly madeThreadRef: RefObject<string | null>;
  readonly isRunningRef: RefObject<boolean>;
  readonly abortRef: RefObject<AbortController | null>;
  readonly activeRunIdRef: RefObject<string | null>;
  /** Bumped by every history load and every send; a response from an older one is dropped. */
  readonly historyRequestRef: RefObject<number>;
  readonly historyAbortRef: RefObject<AbortController | null>;
  readonly setIsRunning: (running: boolean) => void;
  readonly setMessages: Dispatch<SetStateAction<ThreadMessageLike[]>>;
  readonly usageLifecycle: { readonly clear: () => void };
  readonly loadErrorText: string;
}

export interface ThreadHistory {
  readonly historyReadiness: HistoryReadiness;
  /** Call it when the server has taken an answer to a pause of `answeredThread`: the history read
   *  before the answer no longer owns the list, and one read after it follows. A thread still
   *  loading is waited for first, since only its load brings every branch. `follow` is what
   *  the answer sets going: a run it starts takes the list, and refreshes at its own end. Nothing
   *  happens when another thread is on screen by then: the answer has no place in it. */
  readonly afterAnswer: (answeredThread: string, follow: () => Promise<void>) => Promise<void>;
}

/** Resolves with whether the thread is the main chat, once the list has said so. */
function useWhenKnown(mainChat: MainChat) {
  const now = useRef(mainChat);
  const waiting = useRef<((mainChat: boolean) => void) | null>(null);
  useLayoutEffect(() => {
    now.current = mainChat;
    if (mainChat !== 'unknown') waiting.current?.(mainChat);
  }, [mainChat]);
  return useCallback(
    (signal: AbortSignal) =>
      new Promise<boolean>((resolve, reject) => {
        if (now.current !== 'unknown') {
          resolve(now.current);
          return;
        }
        waiting.current = resolve;
        signal.addEventListener(
          'abort',
          () => {
            reject(new DOMException('The history is not wanted any more.', 'AbortError'));
          },
          { once: true },
        );
      }),
    [],
  );
}

export function useThreadHistory({
  threadId,
  mainChat,
  runtimeRef,
  usageThreadRef,
  madeThreadRef,
  isRunningRef,
  abortRef,
  activeRunIdRef,
  historyRequestRef,
  historyAbortRef,
  setIsRunning,
  setMessages,
  usageLifecycle,
  loadErrorText,
}: ThreadHistoryArgs): ThreadHistory {
  const [historyReadiness, setHistoryReadiness] = useState<HistoryReadiness>({
    threadId,
    status: threadId.length === 0 ? 'ready' : 'loading',
  });
  const historyReadinessRef = useRef(historyReadiness);
  useEffect(() => {
    historyReadinessRef.current = historyReadiness;
  }, [historyReadiness]);

  const onScreen = useRef(threadId);
  useLayoutEffect(() => {
    onScreen.current = threadId;
  }, [threadId]);

  const whenKnown = useWhenKnown(mainChat);
  /** The load in flight. */
  const loading = useRef<Promise<void> | null>(null);
  // An event, so that another language does not load the thread again.
  const sayLoadFailed = useEffectEvent(() => {
    setMessages([assistantErrorMessage(loadErrorText)]);
  });

  useEffect(() => {
    const isFirstThreadAdoption = usageThreadRef.current === threadId;
    if (isFirstThreadAdoption) {
      usageThreadRef.current = null;
    } else {
      usageLifecycle.clear();
      if (isRunningRef.current) {
        const previousViewer = abortRef.current;
        abortRef.current = null;
        activeRunIdRef.current = null;
        isRunningRef.current = false;
        setIsRunning(false);
        previousViewer?.abort();
      }
    }
    historyRequestRef.current += 1;
    const request = historyRequestRef.current;
    // A chat that takes its id from its own first send has no history to load: what the page
    // shows is all there is, the reason of a refusal included, even once the run is over.
    const made = madeThreadRef.current === threadId;
    madeThreadRef.current = null;
    const adopts = isFirstThreadAdoption && (made || isRunningRef.current);
    const nextHistoryStatus = threadId.length === 0 || adopts ? 'ready' : 'loading';
    queueMicrotask(() => {
      if (request !== historyRequestRef.current) return;
      const current = historyReadinessRef.current;
      if (current.threadId === threadId && current.status === nextHistoryStatus) return;
      const next = { threadId, status: nextHistoryStatus } as const;
      historyReadinessRef.current = next;
      setHistoryReadiness(next);
    });
    const clearLoadedMessages = () => {
      queueMicrotask(() => {
        if (request !== historyRequestRef.current) return;
        setMessages([]);
      });
    };
    historyAbortRef.current?.abort();
    if (threadId.length === 0) {
      historyAbortRef.current = null;
      clearLoadedMessages();
      return;
    }
    if (adopts) {
      historyAbortRef.current = null;
      return;
    }

    const controller = new AbortController();
    historyAbortRef.current = controller;
    clearLoadedMessages();

    // A send drops the load: what is on screen is the thread from then on. A switch or an
    // unmount drops it too, but leaves this thread with nothing to say.
    let left = false;
    const dropped = () => {
      if (!left) setHistoryReadiness({ threadId, status: 'ready' });
    };
    // Not AbortSignal.any: Safari has it from 17.4, and before that no thread would load.
    let late = false;
    const deadline = setTimeout(() => {
      late = true;
      controller.abort(new DOMException('The history took too long.', 'TimeoutError'));
    }, HISTORY_READ_MS);
    const abandoned = () =>
      request !== historyRequestRef.current || (isAbortSignalAborted(controller.signal) && !late);
    const load = whenKnown(controller.signal)
      .then((isMain) => {
        openHistory(threadId, isMain);
        return fetchThreadHistoryTree(threadId, controller.signal);
      })
      .then((tree) => {
        if (abandoned()) {
          dropped();
          return;
        }
        putOnScreen(tree);
        const runtime = runtimeRef.current;
        if (runtime !== null) importThreadTree(runtime.thread, tree);
        setHistoryReadiness({ threadId, status: 'ready' });
      })
      .catch((err: unknown) => {
        if (abandoned() || (!late && err instanceof DOMException && err.name === 'AbortError')) {
          dropped();
          return;
        }
        sayLoadFailed();
        setHistoryReadiness({ threadId, status: 'error' });
      })
      .finally(() => {
        clearTimeout(deadline);
        if (request === historyRequestRef.current) historyAbortRef.current = null;
        if (loading.current === load) loading.current = null;
      });
    loading.current = load;

    return () => {
      left = true;
      controller.abort();
    };
  }, [
    threadId,
    usageLifecycle,
    runtimeRef,
    usageThreadRef,
    madeThreadRef,
    isRunningRef,
    abortRef,
    activeRunIdRef,
    historyRequestRef,
    historyAbortRef,
    setIsRunning,
    setMessages,
    whenKnown,
  ]);

  const afterAnswer = useCallback(
    async (answeredThread: string, follow: () => Promise<void>) => {
      if (answeredThread !== onScreen.current) return;
      if (loading.current !== null) {
        await loading.current;
        // A message sent meanwhile has closed the pause, and its run owns the thread.
        if (answeredThread !== onScreen.current || isRunningRef.current) return;
      }
      historyRequestRef.current += 1;
      const request = historyRequestRef.current;
      await follow();
      // A run, a send, a later answer or another thread owns the list from here on.
      if (request !== historyRequestRef.current || isRunningRef.current) return;
      // Not awaited: the card is done with. When it fails, what the answer said stays on screen.
      void fetchThreadHistory(answeredThread)
        .then((history) => {
          if (request !== historyRequestRef.current) return;
          showHistory(setMessages, history);
        })
        .catch(() => undefined);
    },
    [historyRequestRef, isRunningRef, setMessages],
  );

  return { historyReadiness, afterAnswer };
}
