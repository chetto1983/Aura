import { useConversation } from '../../conversations/useConversations';
import { usePublishChatActivity } from './chatActivity';

/**
 * What the chat publishes while it is not mounted: whether the open conversation still has a
 * run, as its row says. Mounting it reads the row again, so a run started since the chat last
 * read it is seen; the query polls while a run is live.
 */
export function AwayChatActivity({ conversationId }: { readonly conversationId: string }) {
  const { data } = useConversation(conversationId);
  const running = Boolean(data?.live_run_id);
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
