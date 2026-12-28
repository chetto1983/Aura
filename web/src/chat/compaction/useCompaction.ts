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
import {
  CONVERSATION_KEY,
  CONVERSATION_ROT_EVENTS_KEY,
} from '../../conversations/useConversations';

// useCompaction — the `/compact` command's state, in the one place both surfaces read it:
// the composer (which runs it and reports the outcome) and the transcript (which draws the
// marker at the watermark). One hook rather than two, so the marker cannot lag the command
// that moved it.

export const COMPACTION_KEY = 'conversation-compaction';

export interface CompactionHandle {
  /** The stored summary, or NO_COMPACTION while loading / when there is none. */
  readonly state: CompactionState;
  /** True while this conversation's latest request is in flight — the summarizer takes seconds. */
  readonly running: boolean;
  /** Why this conversation's last request did not happen; cleared when its next one starts. */
  readonly failure: CompactionFailure | undefined;
  /** True until the marker of this conversation's own `/compact` has been scrolled into view. */
  readonly reveal: boolean;
  /** The marker calls it once it has scrolled into view. */
  readonly revealed: () => void;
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
 * remounted when the operator switches conversation, so each conversation keeps its own
 * outcome until it is resolved: a running line, a refusal, or a marker still to reveal waits
 * for the operator to come back, whatever was asked elsewhere meanwhile.
 */
export function useCompaction(threadId: string, branch: BranchOnScreen): CompactionHandle {
  const { leafSeq, shows, drawn } = branch;
  const queryClient = useQueryClient();
  const [outcomes, setOutcomes] = useState<ReadonlyMap<string, Outcome>>(() => new Map());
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

  // Only the conversation's latest request may settle its outcome: an earlier one answering
  // late would otherwise replace the line of the one still running.
  const settle = useCallback((request: CompactionRequest, outcome: Outcome | undefined) => {
    setOutcomes((all) => {
      if (all.get(request.threadId)?.request !== request) return all;
      return withOutcome(all, request.threadId, outcome);
    });
  }, []);

  // The callbacks read the thread from the request, never from the render: a pending mutation
  // runs the options of the latest render, which after a switch name the other conversation.
  // They are the hook's options rather than mutate()'s, which run for the latest call only.
  const mutation = useMutation({
    mutationFn: (request: CompactionRequest) => compactConversation(request.threadId, request.leaf),
    onSuccess: (result, request) => {
      // The summary puts the chat's fill and its failures behind it.
      for (const key of [CONVERSATION_KEY, CONVERSATION_ROT_EVENTS_KEY])
        void queryClient.invalidateQueries({ queryKey: [key, request.threadId] });
      const queryKey = [COMPACTION_KEY, request.threadId, request.leaf ?? null];
      if (result.made_at_seq <= 0) {
        // The server could not place this summary (a concurrent compaction won, or the
        // position read failed). The marker on screen stays until the read says what the
        // branch holds now, and nothing is revealed: a reveal left pending would scroll that
        // read's marker into view on some later return, with no command behind it.
        void queryClient.invalidateQueries({ queryKey, exact: true });
        settle(request, undefined);
        return;
      }
      // The POST already carries the new state, so the marker moves on the response rather
      // than on a follow-up read: the summarizer call took seconds, and a second round-trip
      // to learn what we were just told would be visible.
      queryClient.setQueryData(queryKey, result);
      settle(request, { phase: 'reveal', request });
    },
    onError: (error: unknown, request) => {
      const reason = error instanceof CompactionError ? error.reason : 'failed';
      settle(request, { phase: 'failed', request, reason });
    },
  });

  const { mutate } = mutation;
  const run = useCallback(() => {
    if (threadId.length === 0) return;
    const request: CompactionRequest = { threadId, leaf: leafSeq };
    setOutcomes((all) => withOutcome(all, threadId, { phase: 'running', request }));
    mutate(request);
  }, [mutate, threadId, leafSeq]);

  const dismissFailure = useCallback(() => {
    setOutcomes((all) =>
      all.get(threadId)?.phase === 'failed' ? withOutcome(all, threadId, undefined) : all,
    );
  }, [threadId]);

  const revealed = useCallback(() => {
    setOutcomes((all) =>
      all.get(threadId)?.phase === 'reveal' ? withOutcome(all, threadId, undefined) : all,
    );
  }, [threadId]);

  const outcome = outcomes.get(threadId);
  return {
    state: data ?? NO_COMPACTION,
    running: outcome?.phase === 'running',
    failure: outcome?.phase === 'failed' ? outcome.reason : undefined,
    reveal: outcome?.phase === 'reveal' && outcome.request.leaf === leafSeq,
    revealed,
    run,
    dismissFailure,
  };
}

interface CompactionRequest {
  readonly threadId: string;
  readonly leaf: number | undefined;
}

/** A conversation's latest request, until the operator has seen how it ended. */
type Outcome =
  | { readonly phase: 'running'; readonly request: CompactionRequest }
  | {
      readonly phase: 'failed';
      readonly request: CompactionRequest;
      readonly reason: CompactionFailure;
    }
  | { readonly phase: 'reveal'; readonly request: CompactionRequest };

function withOutcome(
  all: ReadonlyMap<string, Outcome>,
  threadId: string,
  outcome: Outcome | undefined,
): ReadonlyMap<string, Outcome> {
  const next = new Map(all);
  if (outcome === undefined) next.delete(threadId);
  else next.set(threadId, outcome);
  return next;
}
