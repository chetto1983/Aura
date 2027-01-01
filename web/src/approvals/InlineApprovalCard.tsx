import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { MessageSquareText } from 'lucide-react';
import { useServerLabel } from '../chat/toolLabel';
import { QuestionCard } from '../questions/QuestionCard';
import { ApprovalReply } from './ApprovalAnswers';
import { AnswerReceipt, ApprovalFrame, CancelRun, ExpiredReceipt } from './ApprovalFrame';
import { approvalHeading, approvalQuestion } from './approvalQuestion';
import { isDestructiveApproval, isTerminal } from './approvalState';
import { ApprovalValues } from './ApprovalValues';
import { useApprovalAnswer, type ApprovalAnswerProps } from './useApprovalAnswer';

interface InlineApprovalCardProps extends ApprovalAnswerProps {
  /** True while the owning run is actively streaming; gates cancel confirmation. */
  readonly isStreaming?: boolean;
}

/**
 * One paused request in the thread: an ask_user question, as the QuestionCard of spec 2026-09-25,
 * or an approval the server closed. The approvals still waiting share the ApprovalGroupCard. The
 * URL capability token never appears as a visible field.
 */
export function InlineApprovalCard({ isStreaming, ...props }: InlineApprovalCardProps) {
  const { t } = useTranslation();
  const { approval } = props;
  const answer = useApprovalAnswer(props);
  const serverOf = useServerLabel();
  const baseId = useId();
  const titleId = `${baseId}-title`;
  const descriptionId = `${baseId}-question`;
  const frame = {
    titleId,
    descriptionId,
    dataAttributes: { 'data-approval-token': approval.token },
  };

  if (approval.kind === 'approval') {
    return (
      <ApprovalFrame
        {...frame}
        {...approvalHeading(approval, t, serverOf)}
        destructive={isDestructiveApproval(approval)}
        messages={approval.message !== undefined}
      >
        <div id={descriptionId}>
          <ApprovalValues approval={approval} waiting={false} />
        </div>
        <ExpiredReceipt />
      </ApprovalFrame>
    );
  }

  return (
    <QuestionCard
      {...frame}
      icon={<MessageSquareText aria-hidden="true" className="size-5 text-accent-text" />}
      title={t('approval.frame.input')}
      description={approvalQuestion(approval, t)}
    >
      {isTerminal(approval) ? (
        <ExpiredReceipt />
      ) : answer.outcome !== undefined ? (
        <AnswerReceipt approval={approval} outcome={answer.outcome} given={answer.given} />
      ) : (
        <ApprovalReply
          approval={approval}
          answer={answer}
          labelledBy={titleId}
          cancel={<CancelRun answer={answer} isStreaming={isStreaming} />}
        />
      )}
    </QuestionCard>
  );
}
