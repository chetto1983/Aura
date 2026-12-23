import { useEffect } from 'react';
import { useQuery } from '@tanstack/react-query';
import { HttpError } from '../../api/json';
import { CONVERSATION_KEY, fetchConversation } from '../../conversations/useConversations';
import { usePublishChatActivity } from './chatActivity';

// A chat left as a message is sent can be read before the server has registered the run.
const SECOND_LOOK_MS = 3000;

/**
 * What the chat publishes while it is not mounted: whether the open conversation still has a
 * run, as its row says. The row is read on mounting and once more, then polled while a run is
 * live. A failed read says nothing is running; a 404 is final, so it ends the polling.
 */
export function AwayChatActivity({ conversationId }: { readonly conversationId: string }) {
  const { data, isError, refetch } = useQuery({
    queryKey: [CONVERSATION_KEY, conversationId],
    queryFn: ({ signal }) => fetchConversation(conversationId, signal),
    enabled: conversationId !== '',
    retry: false,
    refetchInterval: (query) => {
      const { error } = query.state;
      if (error instanceof HttpError && error.status === 404) return false;
      return query.state.data?.live_run_id ? 2000 : false;
    },
  });
  useEffect(() => {
    if (conversationId === '') return undefined;
    const timer = window.setTimeout(() => {
      void refetch();
    }, SECOND_LOOK_MS);
    return () => {
      window.clearTimeout(timer);
    };
  }, [conversationId, refetch]);

  const running = !isError && Boolean(data?.live_run_id);
  usePublishChatActivity({
    threadId: conversationId,
    running,
    // No run thread once it ends: the run was not watched, so it gets no "done" beat.
    runThreadId: running ? conversationId : '',
    approvalPending: false,
    questionPending: false,
    lastTurnFailed: false,
    lastTurnParked: false,
  });
  return null;
}
