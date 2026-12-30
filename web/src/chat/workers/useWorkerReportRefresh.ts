import { useEffect, useRef, type Dispatch, type RefObject, type SetStateAction } from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { keepLiveTimes } from '../liveTimes';
import { backendSeqOf, lastSeqOf } from '../messageSeq';
import { fetchThreadHistory, putOnScreen } from '../threadHistory';
import { useWorkerStatuses } from './useWorkerStatuses';

// The history has database ids and the live messages their own: a turn that changed id would become
// a branch in the runtime. A message is the turn whose number it has, wherever that stands now:
// another device may have written before it. One without a number (its run reported none, or it
// redirected a run) is told by its place after the last turn found: the next user message, if its
// words are the same, or the assistant message right after, since a resumed turn holds two live.
// Past a user message with other words only a number tells.
export function preserveMessageIDs(
  previous: readonly ThreadMessageLike[],
  snapshot: ThreadMessageLike[],
): ThreadMessageLike[] {
  const numbered = new Map(snapshot.map((message, index) => [backendSeqOf(message), index]));
  const ids = new Map<number, string>();
  let found = -1;
  let lost = false;
  for (const message of previous) {
    const seq = backendSeqOf(message);
    let at = seq === undefined ? undefined : numbered.get(seq);
    if (at === undefined && lost) continue;
    lost = false;
    if (at === undefined && message.role === 'user') {
      at = snapshot.findIndex(({ role }, index) => index > found && role === 'user');
      lost = JSON.stringify(snapshot[at]?.content) !== JSON.stringify(message.content);
      if (lost) continue;
    } else if (at === undefined) {
      at = found + 1;
      if (found < 0 || snapshot[at]?.role !== 'assistant') continue;
    }
    found = at;
    if (message.id !== undefined) ids.set(at, message.id);
  }
  if (ids.size === 0) return snapshot;
  return snapshot.map((message, index) => ({ ...message, id: ids.get(index) ?? message.id }));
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

/** Puts the history on screen, in place of what the thread shows. */
export function showHistory(
  setMessages: Dispatch<SetStateAction<ThreadMessageLike[]>>,
  history: ThreadMessageLike[],
): void {
  putOnScreen(history);
  setMessages((previous) => withHistory(previous, history));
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
  const { statuses, coordinator } = useWorkerStatuses(threadId);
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
        showHistory(setMessages, messages);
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
