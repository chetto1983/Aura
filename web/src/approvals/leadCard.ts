import { isPendingQuestion, type ElicitationItem } from '../questions/useThreadElicitations';
import type { Approval } from './useApprovals';
import type { MessageDraft } from './useThreadMessageDrafts';

/** The first card still waiting on the operator, in the order the thread draws them. */
export function leadCardId(
  drafts: readonly MessageDraft[],
  approvals: readonly Approval[],
  elicitations: readonly ElicitationItem[],
): string | undefined {
  return (
    drafts.find((draft) => draft.status === 'pending')?.id ??
    approvals.find((approval) => approval.terminal !== true)?.token ??
    elicitations.find(isPendingQuestion)?.question.id
  );
}
