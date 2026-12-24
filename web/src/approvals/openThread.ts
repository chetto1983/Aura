import { useEffect, useLayoutEffect, useRef, useSyncExternalStore } from 'react';
import { decisionOf, type ThreadApprovalGroup } from './approvalGroup';
import type { ApprovalAnswerProps } from './useApprovalAnswer';

// The thread on screen, as a card outside it needs it: an approval of that thread answered from the
// side panel goes through the thread, which then goes on by itself, once. An approval of any other
// conversation has nobody here, and the server is asked to go on.

/** What a card tells the thread it belongs to about its answer. */
export type ThreadLifecycle = {
  readonly [
    Event in 'onResolutionStarted' | 'onResolutionFailed' | 'onResolved' | 'isStopping'
  ]-?: NonNullable<ApprovalAnswerProps[Event]>;
};

interface OpenThread {
  readonly threadId: string;
  readonly lifecycle: ThreadLifecycle;
}

const NOBODY: ThreadLifecycle = {
  onResolutionStarted: () => false,
  onResolutionFailed: () => undefined,
  onResolved: () => undefined,
  isStopping: () => false,
};

let open: OpenThread | undefined;
const listeners = new Set<() => void>();

function put(thread: OpenThread | undefined) {
  open = thread;
  for (const listener of listeners) listener();
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

/** Says which thread is on screen while it is. decided closes the approval's line in its card. */
export function usePublishOpenThread(
  threadId: string,
  lifecycle: ThreadLifecycle,
  decided: ThreadApprovalGroup['decidedOutside'],
): void {
  const latest = useRef({ lifecycle, decided });
  useLayoutEffect(() => {
    latest.current = { lifecycle, decided };
  });
  useEffect(() => {
    if (threadId === '') return;
    const thread: OpenThread = {
      threadId,
      lifecycle: {
        onResolutionStarted: (attempt) => latest.current.lifecycle.onResolutionStarted(attempt),
        onResolutionFailed: (attempt) => latest.current.lifecycle.onResolutionFailed(attempt),
        onResolved: (resolution) => {
          const { approval, outcome } = resolution;
          latest.current.decided(approval, decisionOf(resolution), outcome === 'pending');
          return latest.current.lifecycle.onResolved(resolution);
        },
        isStopping: (id) => latest.current.lifecycle.isStopping(id),
      },
    };
    put(thread);
    return () => {
      if (open === thread) put(undefined);
    };
  }, [threadId]);
}

/** Who goes on from an answer given outside the thread. */
export function useLifecycleOf(conversationId: string): ThreadLifecycle {
  const thread = useSyncExternalStore(subscribe, () => open);
  return thread?.threadId === conversationId ? thread.lifecycle : NOBODY;
}
