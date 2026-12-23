import { useState, type ComponentProps } from 'react';
import { ApprovalGroupCard } from '../ApprovalGroupCard';
import { useApprovalGroup } from '../approvalGroup';
import { InlineApprovalCard } from '../InlineApprovalCard';
import { leadCardId } from '../leadCard';
import { ThreadApprovalCards } from '../ThreadApprovalCards';

const NO_CALLS: readonly string[] = [];

type CardProps = ComponentProps<typeof InlineApprovalCard>;

/** One request as the thread draws it: an approval that waits is the group's card. */
export function RequestCard(props: CardProps) {
  const [rows] = useState([props.approval]);
  const { group, decided, cancelled, toggle } = useApprovalGroup(rows, NO_CALLS);
  if (group.lines.length === 0) return <InlineApprovalCard {...props} />;
  const { approval: _, ...lifecycle } = props;
  return (
    <ApprovalGroupCard
      {...lifecycle}
      group={group}
      onDecided={decided}
      onCancelled={cancelled}
      onToggle={toggle}
      lead
    />
  );
}

type ThreadCardsProps = Omit<ComponentProps<typeof ThreadApprovalCards>, 'approvalGroup'> & {
  readonly callIds?: readonly string[];
};

/** The thread's cards, wired as ExternalStoreChat wires them. */
export function ThreadCards({ callIds = NO_CALLS, ...props }: ThreadCardsProps) {
  const approvalGroup = useApprovalGroup(props.approvals, callIds);
  const leadCard = leadCardId(
    props.messageDrafts?.drafts ?? [],
    props.approvals,
    approvalGroup.group,
    props.elicitations ?? [],
  );
  return <ThreadApprovalCards leadCard={leadCard} {...props} approvalGroup={approvalGroup} />;
}
