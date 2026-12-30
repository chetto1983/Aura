import { useEffect, useRef, type Dispatch, type RefObject, type SetStateAction } from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { lastSeqOf } from './messageSeq';
import { showHistory } from './showHistory';
import { fetchThreadHistory } from './threadHistory';
import { useWorkerStatuses } from './workers/useWorkerStatuses';

/**
 * Follows the runs of the open conversation that this page did not start: the answer to a background
 * job, or one asked for on another device. `onRun` has the conversation read again, which finds the
 * live run to attach to; the history brings what the run's own stream does not, the message it
 * answers and the turns' numbers.
 */
export function useRunRefresh({
  threadId,
  isRunning,
  historyRequestRef,
  historySeqRef,
  setMessages,
  onRun,
}: {
  readonly threadId: string;
  readonly isRunning: boolean;
  readonly historyRequestRef: { readonly current: number };
  /** Told the last turn of the history put on screen (useWrittenElsewhere). */
  readonly historySeqRef?: RefObject<number>;
  readonly setMessages: Dispatch<SetStateAction<ThreadMessageLike[]>>;
  readonly onRun?: (threadId: string) => void;
}) {
  const { coordinator } = useWorkerStatuses(threadId);
  const applied = useRef('');
  const revision = coordinator === undefined ? '' : `${coordinator.run_id}:${coordinator.status}`;
  useEffect(() => {
    if (revision.length > 0) onRun?.(threadId);
  }, [threadId, revision, onRun]);
  useEffect(() => {
    if (threadId.length === 0 || revision.length === 0 || isRunning) return;
    const key = `${threadId}:${revision}`;
    if (applied.current === key) return;
    const generation = historyRequestRef.current;
    const controller = new AbortController();
    void fetchThreadHistory(threadId, controller.signal)
      .then((messages) => {
        // A send or conversation switch owns the history once it advances this
        // existing generation. A late refresh must never replace that work.
        if (controller.signal.aborted || historyRequestRef.current !== generation) return;
        applied.current = key;
        if (historySeqRef !== undefined) historySeqRef.current = lastSeqOf(messages);
        showHistory(setMessages, messages);
      })
      .catch(() => undefined);
    return () => {
      controller.abort();
    };
  }, [threadId, revision, isRunning, historyRequestRef, historySeqRef, setMessages]);
}
