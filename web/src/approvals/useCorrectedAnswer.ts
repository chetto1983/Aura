import { dropRead, useMessageEdit, withTexts, type MessageEdit } from './messageEdits';
import {
  useApprovalAnswer,
  type ApprovalAnswer,
  type ApprovalAnswerProps,
} from './useApprovalAnswer';
import type { Approval } from './useApprovals';

export interface CorrectedAnswer {
  readonly edit: MessageEdit;
  readonly answer: ApprovalAnswer;
  /** The approval as it would leave now, or as it left. */
  readonly corrected: Approval;
  /** Its fields are open, and no answer is on its way. */
  readonly writing: boolean;
}

/** One waiting approval with the correction it shares with every place that shows it, and the
 *  answer that sends both. */
export function useCorrectedAnswer({
  approval,
  onResolutionStarted,
  ...lifecycle
}: Omit<ApprovalAnswerProps, 'correction'>): CorrectedAnswer {
  const edit = useMessageEdit(approval.token);
  const { whole = {}, saved } = edit;
  const corrected = withTexts(approval, whole, saved);
  const answer = useApprovalAnswer({
    ...lifecycle,
    approval,
    correction: corrected === approval ? undefined : { approval: corrected, edits: saved },
    onResolutionStarted: (attempt) => {
      dropRead(approval.token);
      return onResolutionStarted?.(attempt);
    },
  });
  return {
    edit,
    answer,
    corrected: answer.sent ?? corrected,
    writing: !answer.busy && edit.draft !== undefined,
  };
}
