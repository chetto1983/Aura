import { useCallback, useEffect, useRef, useState } from 'react';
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
/** The least a refusal is on screen: a command that did nothing never does so in silence. */
const REFUSAL_MS = 5000;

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
  /** The card a refusal speaks of has been answered. */
  readonly cardAnswered: () => void;
  /** Told what the server holds of the chat now: another device may have cleared it. */
  readonly onLook: (conversation: Conversation) => void;
}

/** `/clear`: from the next message the model reads nothing of what the chat holds.
 * `answering`: this page has an answer running. */
export function useThreadClear(threadId: string, answering: boolean): ThreadClear {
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

  // Kept from the send on: the card may be answered before the refusal lands.
  const [answered, setAnswered] = useState(false);
  const [shownLong, setShownLong] = useState(false);

  const { mutate, reset, variables, data, error, submittedAt } = useMutation({
    mutationFn: (id: string) =>
      postJSON<{ cleared_seq: number }>(`/api/conversations/${encodeURIComponent(id)}/clear`, {}),
    onSuccess: ({ cleared_seq }, id) => {
      queryClient.setQueryData<Conversation>([CONVERSATION_KEY, id], (row) =>
        row === undefined ? row : { ...row, ClearedSeq: cleared_seq },
      );
      void queryClient.invalidateQueries({ queryKey: [CONVERSATION_KEY, id] });
    },
    // The answer may be another device's, of which the page learns by reading the chat again.
    onError: (refused, id) => {
      if (failureOf(refused) === 'busy')
        void queryClient.invalidateQueries({ queryKey: [CONVERSATION_KEY, id] });
    },
  });
  const run = useCallback(() => {
    if (threadId === '') return;
    setAnswered(false);
    setShownLong(false);
    mutate(threadId);
  }, [mutate, threadId]);
  const cardAnswered = useCallback(() => {
    setAnswered(true);
  }, []);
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

  const failure = here && error !== null ? failureOf(error) : undefined;
  useEffect(() => {
    if (failure === undefined) return undefined;
    const read = setTimeout(() => {
      setShownLong(true);
    }, REFUSAL_MS);
    return () => {
      clearTimeout(read);
    };
  }, [failure, submittedAt]);
  // A busy chat may have no run to watch (a result or a card being written): with none seen, the
  // refusal has nothing left to wait for.
  const running = answering || conversation?.live_run_id !== undefined;
  const stale = shownLong && ((failure === 'busy' && !running) || (failure === 'card' && answered));
  useEffect(() => {
    if (stale) reset();
  }, [stale, reset]);

  // Only a refusal: reset while a `/clear` is on its way would lose how it ends.
  const dismiss = useCallback(() => {
    if (error !== null) reset();
  }, [error, reset]);

  return {
    clearedSeq: clearedSeq ?? 0,
    done,
    failure,
    dismiss,
    run,
    cardAnswered,
    onLook,
  };
}

function failureOf(error: Error): ClearFailure {
  return (error instanceof HttpError ? REFUSALS[error.status] : undefined) ?? 'failed';
}
