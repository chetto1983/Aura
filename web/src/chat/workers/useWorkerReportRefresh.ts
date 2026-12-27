import { useEffect, useRef, type Dispatch, type RefObject, type SetStateAction } from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { keepLiveTimes } from '../liveTimes';
import { lastSeqOf } from '../messageSeq';
import { fetchThreadHistory } from '../threadHistory';
import { useWatchWorker } from './workerWatchControls';

// Live turns have client IDs; snapshots have database IDs. Replacing the IDs of
// the same turns makes assistant-ui create edit branches. Match the user messages
// by position (including repeated prompts), never by text alone, up to the first that
// differs, and every assistant message after each by position: a resumed turn holds two
// live (the paused call, then the resume), and a snapshot may hold more than the live turn.
export function preserveMessageIDs(
  previous: readonly ThreadMessageLike[],
  snapshot: ThreadMessageLike[],
): ThreadMessageLike[] {
  const users = (messages: readonly ThreadMessageLike[]) =>
    messages.flatMap((message, index) => (message.role === 'user' ? [index] : []));
  const before = users(previous),
    after = users(snapshot);
  const differs = before.findIndex(
    (index, i) =>
      JSON.stringify(previous[index]?.content) !==
      JSON.stringify(snapshot[after[i] ?? -1]?.content),
  );
  const same = differs === -1 ? before : before.slice(0, differs);
  if (same.length === 0 && before.length > 0) return snapshot;
  const aliases = new Map<number, string>();
  same.forEach((index, i) => {
    const target = after[i];
    if (target === undefined) return;
    const id = previous[index]?.id;
    if (id !== undefined) aliases.set(target, id);
    for (
      let step = 1;
      previous[index + step]?.role === 'assistant' && snapshot[target + step]?.role === 'assistant';
      step++
    ) {
      const assistantID = previous[index + step]?.id;
      if (assistantID !== undefined) aliases.set(target + step, assistantID);
    }
  });
  return snapshot.map((message, index) => {
    const id = aliases.get(index);
    return id === undefined ? message : { ...message, id };
  });
}

/** The history in place of what the thread shows, with what only this tab saw. */
export function withHistory(
  previous: readonly ThreadMessageLike[],
  history: ThreadMessageLike[],
): ThreadMessageLike[] {
  const matched = preserveMessageIDs(previous, history);
  // The history itself when the turns do not match: nothing in them can be told the same.
  return matched === history ? history : keepLiveTimes(previous, matched);
}

export function useWorkerReportRefresh({
  threadId,
  isRunning,
  historyRequestRef,
  historySeqRef,
  setMessages,
  onCoordinatorRun,
}: {
  readonly threadId: string;
  readonly isRunning: boolean;
  readonly historyRequestRef: { readonly current: number };
  /** Told the last turn of the history put on screen (useWrittenElsewhere). */
  readonly historySeqRef?: RefObject<number>;
  readonly setMessages: Dispatch<SetStateAction<ThreadMessageLike[]>>;
  readonly onCoordinatorRun?: (threadId: string) => void;
}) {
  const { statuses, coordinator } = useWatchWorker();
  const reported = [...statuses.values()]
    .filter((worker) => worker.reported)
    .map((worker) => worker.child_id)
    .sort()
    .join(',');
  const applied = useRef('');
  const coordinatorRevision =
    coordinator === undefined ? '' : `${coordinator.run_id}:${coordinator.status}`;
  useEffect(() => {
    if (coordinatorRevision.length > 0) onCoordinatorRun?.(threadId);
  }, [threadId, coordinatorRevision, onCoordinatorRun]);
  useEffect(() => {
    if (
      threadId.length === 0 ||
      (reported.length === 0 && coordinatorRevision.length === 0) ||
      isRunning
    )
      return;
    const key = `${threadId}:${reported}:${coordinatorRevision}`;
    if (applied.current === key) return;
    const generation = historyRequestRef.current;
    const controller = new AbortController();
    void fetchThreadHistory(threadId, controller.signal)
      .then((messages) => {
        // A send or conversation switch owns the history once it advances this
        // existing generation. A late report refresh must never replace that work.
        if (controller.signal.aborted || historyRequestRef.current !== generation) return;
        applied.current = key;
        if (historySeqRef !== undefined) historySeqRef.current = lastSeqOf(messages);
        setMessages((previous) => withHistory(previous, messages));
      })
      .catch(() => undefined);
    return () => {
      controller.abort();
    };
  }, [
    threadId,
    reported,
    coordinatorRevision,
    isRunning,
    historyRequestRef,
    historySeqRef,
    setMessages,
  ]);
}
