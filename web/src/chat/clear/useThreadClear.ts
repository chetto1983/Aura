import { useCallback, useEffect, useRef } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { HttpError, postJSON } from '../../api/json';
import {
  CONVERSATION_KEY,
  CONVERSATION_ROT_EVENTS_KEY,
  useConversation,
  type Conversation,
} from '../../conversations/useConversations';
import { COMPACTION_KEY } from '../compaction/useCompaction';

/** How long the status region keeps the words a screen reader says. */
const SPOKEN_MS = 3000;

/** Why a chat was not cleared, as an i18n key under `chat.clear`. */
export type ClearFailure = 'busy' | 'card' | 'failed';

const REFUSALS: Partial<Record<number, ClearFailure>> = { 409: 'busy', 423: 'card' };

export interface ThreadClear {
  /** The turn the chat's line stands after, 0 for none. */
  readonly clearedSeq: number;
  /** This page's own `/clear` has just happened in the chat. */
  readonly done: boolean;
  readonly failure: ClearFailure | undefined;
  readonly dismiss: () => void;
  readonly run: () => void;
  /** Told what the server holds of the chat now: another device may have cleared it. */
  readonly onLook: (conversation: Conversation) => void;
}

/** `/clear`: from the next message the model reads nothing of what the chat holds. */
export function useThreadClear(threadId: string): ThreadClear {
  const queryClient = useQueryClient();
  const conversation = useConversation(threadId).data;
  const clearedSeq = conversation === undefined ? undefined : (conversation.ClearedSeq ?? 0);

  // Whoever cleared it, an earlier summary is no longer true.
  const known = useRef({ threadId, clearedSeq });
  useEffect(() => {
    const before = known.current;
    known.current = { threadId, clearedSeq };
    if (before.threadId !== threadId || before.clearedSeq === undefined) return;
    if (clearedSeq === undefined || clearedSeq === before.clearedSeq) return;
    void queryClient.invalidateQueries({ queryKey: [COMPACTION_KEY, threadId] });
    void queryClient.invalidateQueries({ queryKey: [CONVERSATION_ROT_EVENTS_KEY, threadId] });
  }, [clearedSeq, queryClient, threadId]);

  const { mutate, reset, variables, data, error } = useMutation({
    mutationFn: (id: string) =>
      postJSON<{ cleared_seq: number }>(`/api/conversations/${encodeURIComponent(id)}/clear`, {}),
    onSuccess: ({ cleared_seq }, id) => {
      queryClient.setQueryData<Conversation>([CONVERSATION_KEY, id], (row) =>
        row === undefined ? row : { ...row, ClearedSeq: cleared_seq },
      );
      void queryClient.invalidateQueries({ queryKey: [CONVERSATION_KEY, id] });
    },
  });
  const run = useCallback(() => {
    if (threadId !== '') mutate(threadId);
  }, [mutate, threadId]);
  const onLook = useCallback(
    ({ ClearedSeq = 0 }: Conversation) => {
      const queryKey = [CONVERSATION_KEY, threadId];
      if (ClearedSeq > (queryClient.getQueryData<Conversation>(queryKey)?.ClearedSeq ?? 0))
        void queryClient.invalidateQueries({ queryKey });
    },
    [queryClient, threadId],
  );

  const here = variables === threadId;
  const done = here && data !== undefined && data.cleared_seq > 0;
  useEffect(() => {
    if (!done) return undefined;
    const spoken = setTimeout(reset, SPOKEN_MS);
    return () => {
      clearTimeout(spoken);
    };
  }, [done, reset]);

  // Only a refusal: reset while a `/clear` is on its way would lose how it ends.
  const dismiss = useCallback(() => {
    if (error !== null) reset();
  }, [error, reset]);

  return {
    clearedSeq: clearedSeq ?? 0,
    done,
    failure: here && error !== null ? failureOf(error) : undefined,
    dismiss,
    run,
    onLook,
  };
}

function failureOf(error: Error): ClearFailure {
  return (error instanceof HttpError ? REFUSALS[error.status] : undefined) ?? 'failed';
}
