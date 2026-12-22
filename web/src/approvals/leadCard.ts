import { isPendingQuestion, type ElicitationItem } from '../questions/useThreadElicitations';
import { waits, type ApprovalGroup } from './approvalGroup';
import type { Approval } from './useApprovals';
import type { MessageDraft } from './useThreadMessageDrafts';

/** The group's open line as a lead card: each one that opens by itself is a new card to bring into
 *  view. */
export function groupLeadId(group: ApprovalGroup): string {
  return `${group.lead ?? ''}:${String(group.opened)}`;
}

function approvalLead(approvals: readonly Approval[], group: ApprovalGroup): string | undefined {
  for (const row of approvals) {
    if (row.terminal === true) continue;
    const line = group.lines.find(({ approval }) => approval.token === row.token);
    if (line === undefined) return row.token;
    // One decided here stays listed for a moment, and waits for nobody.
    if (waits(line)) return groupLeadId(group);
  }
  return undefined;
}

/** The first card still waiting on the operator, in the order the thread draws them. */
export function leadCardId(
  drafts: readonly MessageDraft[],
  approvals: readonly Approval[],
  group: ApprovalGroup,
  elicitations: readonly ElicitationItem[],
): string | undefined {
  return (
    drafts.find((draft) => draft.status === 'pending')?.id ??
    approvalLead(approvals, group) ??
    elicitations.find(isPendingQuestion)?.question.id
  );
}
