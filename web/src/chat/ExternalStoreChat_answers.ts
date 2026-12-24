import { useCallback, useLayoutEffect, useRef, type Dispatch, type SetStateAction } from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { turnWaits, useApprovalGroup, waits } from '../approvals/approvalGroup';
import { leadCardId } from '../approvals/leadCard';
import { usePublishOpenThread } from '../approvals/openThread';
import type { Approval } from '../approvals/useApprovals';
import { useThreadApprovals } from '../approvals/useThreadApprovals';
import { useThreadMessageDrafts } from '../approvals/useThreadMessageDrafts';
import { isPendingQuestion, type ElicitationItem } from '../questions/useThreadElicitations';
import { settleApproval, toolCallIdsInOrder } from './ExternalStoreChat_folds';
import type { ThreadHistory } from './ExternalStoreChat_history';
import type { Stop } from './ExternalStoreChat_stop';
import { useApprovalFocus } from './useApprovalFocus';

// ExternalStoreChat_answers — the cards that wait for the person in the thread, and what an answer
// sets going. Split out of ExternalStoreChat.tsx on touch (600-LOC cap).

const NO_APPROVALS: readonly Approval[] = [];

export interface ThreadAnswersArgs {
  readonly threadId: string;
  readonly messages: ThreadMessageLike[];
  readonly setMessages: Dispatch<SetStateAction<ThreadMessageLike[]>>;
  readonly isRunning: boolean;
  readonly history: ThreadHistory;
  readonly elicitations: readonly ElicitationItem[];
  readonly composerInput: HTMLTextAreaElement | null;
  readonly stop: Pick<Stop, 'state' | 'goOn' | 'follow'>;
}

export function useThreadAnswers({
  threadId,
  messages,
  setMessages,
  isRunning,
  history: { historyReadiness, afterAnswer },
  elicitations,
  composerInput,
  stop: { state, goOn, follow },
}: ThreadAnswersArgs) {
  const focusRef = useRef<(next: Approval | undefined) => void>(() => undefined);
  const dispatchFocus = useCallback((next: Approval | undefined) => {
    focusRef.current(next);
  }, []);
  const resumeRun = useCallback(async () => {
    if (threadId.length > 0) await goOn(threadId);
  }, [goOn, threadId]);

  const threadApprovals = useThreadApprovals(threadId, resumeRun, dispatchFocus);
  const messageDrafts = useThreadMessageDrafts(threadId, isRunning, goOn, afterAnswer);
  const isLoadOfThread = historyReadiness.threadId === threadId;
  // The cards wait for it: it orders the calls, and an answer needs a thread to change.
  const historySettled = isLoadOfThread && historyReadiness.status !== 'loading';
  const approvalGroup = useApprovalGroup(
    historySettled ? threadApprovals.approvals : NO_APPROVALS,
    toolCallIdsInOrder(messages),
    state.runs,
  );
  const answers = follow({
    onResolutionStarted: threadApprovals.onResolutionStarted,
    onResolutionFailed: threadApprovals.onResolutionFailed,
    onResolved: (resolution) =>
      afterAnswer(resolution.approval.conversation_id, () => {
        setMessages((prev) => settleApproval(prev, resolution));
        return threadApprovals.onResolved(resolution);
      }),
  });
  usePublishOpenThread(threadId, answers, approvalGroup.decidedOutside);
  const leadCard = leadCardId(
    messageDrafts.drafts,
    threadApprovals.approvals,
    approvalGroup.group,
    elicitations,
  );
  const requestFocus = useApprovalFocus(
    threadId,
    threadApprovals.isPending,
    isRunning,
    composerInput,
    approvalGroup.group.lines.some(waits) ? approvalGroup.group.open : undefined,
  );
  useLayoutEffect(() => {
    focusRef.current = requestFocus;
    return () => {
      if (focusRef.current === requestFocus) focusRef.current = () => undefined;
    };
  }, [requestFocus]);

  return {
    threadApprovals,
    messageDrafts,
    approvalGroup,
    answers,
    leadCard,
    historyReady: isLoadOfThread && historyReadiness.status === 'ready',
    historySettled,
    // A draft awaiting review locks the composer as an approval does, so it is one.
    approvalPending: threadApprovals.isPending || messageDrafts.isPending,
    // Not for a worker's card, which only the worker waits for.
    turnWaiting: turnWaits(threadApprovals.approvals) || messageDrafts.isPending,
    questionPending: elicitations.some(isPendingQuestion),
  };
}
