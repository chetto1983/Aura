import { useCallback, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  CompactionError,
  NO_COMPACTION,
  compactConversation,
  fetchCompaction,
  type CompactionFailure,
  type CompactionState,
} from './api';

// useCompaction — the `/compact` command's state, in the one place both surfaces read it:
// the composer (which runs it and reports the outcome) and the transcript (which draws the
// marker at the watermark). One hook rather than two, so the marker cannot lag the command
// that moved it.

export const COMPACTION_KEY = 'conversation-compaction';

export interface CompactionHandle {
  /** The stored summary, or NO_COMPACTION while loading / when there is none. */
  readonly state: CompactionState;
  /** True while a requested compaction is in flight — the summarizer takes seconds. */
  readonly running: boolean;
  /** Why the last request did not happen; cleared when the next one starts. */
  readonly failure: CompactionFailure | undefined;
  /** True while `state` is what this tab's own `/compact` answered for the leaf on screen. */
  readonly justCompacted: boolean;
  readonly run: () => void;
  readonly dismissFailure: () => void;
}

/** The branch the transcript draws. */
export interface BranchOnScreen {
  /** Its last turn; undefined while the last message has no seq, or nothing is drawn. */
  readonly leafSeq: number | undefined;
  /** Whether a drawn message starts or ends at the seq. */
  readonly shows: (seq: number) => boolean;
  /** False while the transcript is empty: there is nothing to put a marker on. */
  readonly drawn: boolean;
}

/**
 * The compaction of the branch on screen, which `branch.leafSeq` ends (undefined: the turn
 * written last). The read is keyed by the leaf, so it is made again when a run moves the leaf
 * or a switch changes the branch (spec 2026-10-27, D14).
 *
 * Until that read answers, the previous marker stays if the branch still shows its leaf: the
 * branch only grew, so the marker still describes turns on screen, and dropping it would shift
 * the transcript on every run. After a switch the previous leaf is gone, and so is its marker.
 *
 * The command's outcome belongs to the conversation it was asked in. The chat lane is not
 * remounted when the operator switches conversation, so the request names its thread and only
 * that thread reports it: a refusal, a running line or a result landing after a switch stays
 * with the conversation that asked.
 */
export function useCompaction(threadId: string, branch: BranchOnScreen): CompactionHandle {
  const { leafSeq, shows, drawn } = branch;
  const queryClient = useQueryClient();
  const [failure, setFailure] = useState<ThreadFailure | undefined>(undefined);
  const { data } = useQuery({
    queryKey: [COMPACTION_KEY, threadId, leafSeq ?? null],
    queryFn: ({ signal }) => fetchCompaction(threadId, leafSeq, signal),
    enabled: threadId.length > 0 && drawn,
    retry: false,
    placeholderData: (previous, previousQuery) => {
      const [, previousThread, previousLeaf] = previousQuery?.queryKey ?? [];
      // A read with no leaf was made while the last message had no seq yet: a run of this
      // tab, on the branch on screen.
      const sameBranch =
        previousLeaf === null || (typeof previousLeaf === 'number' && shows(previousLeaf));
      return previousThread === threadId && sameBranch ? previous : undefined;
    },
  });

  // The callbacks read the thread from the request, never from the render: a pending mutation
  // runs the options of the latest render, which after a switch name the other conversation.
  const mutation = useMutation({
    mutationFn: (request: CompactionRequest) => compactConversation(request.threadId, request.leaf),
    onSuccess: (result, request) => {
      // The POST already carries the new state, so the marker moves on the response rather
      // than on a follow-up read: the summarizer call took seconds, and a second round-trip
      // to learn what we were just told would be visible.
      queryClient.setQueryData([COMPACTION_KEY, request.threadId, request.leaf ?? null], result);
    },
    onError: (error: unknown, request) => {
      const reason = error instanceof CompactionError ? error.reason : 'failed';
      setFailure({ threadId: request.threadId, reason });
    },
  });

  const { mutate } = mutation;
  const run = useCallback(() => {
    if (threadId.length === 0) return;
    setFailure(undefined);
    mutate({ threadId, leaf: leafSeq });
  }, [mutate, threadId, leafSeq]);

  const dismissFailure = useCallback(() => {
    setFailure(undefined);
  }, []);

  const askedHere = mutation.variables?.threadId === threadId;
  return {
    state: data ?? NO_COMPACTION,
    running: mutation.isPending && askedHere,
    failure: failure?.threadId === threadId ? failure.reason : undefined,
    justCompacted: mutation.isSuccess && askedHere && mutation.variables.leaf === leafSeq,
    run,
    dismissFailure,
  };
}

interface CompactionRequest {
  readonly threadId: string;
  readonly leaf: number | undefined;
}

interface ThreadFailure {
  readonly threadId: string;
  readonly reason: CompactionFailure;
}
