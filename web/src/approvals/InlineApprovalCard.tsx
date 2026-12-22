import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { MessageSquareText, ShieldCheck, TriangleAlert } from 'lucide-react';
import { CancelControl } from '../questions/CancelControl';
import { QuestionCard } from '../questions/QuestionCard';
import { QuestionReceipt, type ReceiptTone } from '../questions/QuestionReceipt';
import { ApprovalAnswers, ApprovalReply } from './ApprovalAnswers';
import { approvalQuestion } from './approvalQuestion';
import { isDestructiveApproval, isTerminal } from './approvalState';
import { ApprovalValues } from './ApprovalValues';
import {
  useApprovalAnswer,
  type ApprovalAnswer,
  type ApprovalAnswerProps,
} from './useApprovalAnswer';
import type { Approval } from './useApprovals';

// InlineApprovalCard draws one paused request in the thread: an approval as the compact card
// (spec 2026-12-22), an ask_user question as the QuestionCard of spec 2026-09-25. The URL
// capability token never appears as a visible field.

interface Receipt {
  readonly tone: ReceiptTone;
  readonly key: string;
}

const RECEIPTS: Record<NonNullable<ApprovalAnswer['outcome']>, Receipt> = {
  answered: { tone: 'success', key: 'approval.card.answered' },
  declined: { tone: 'neutral', key: 'approval.card.declined' },
  cancelled: { tone: 'danger', key: 'approval.card.cancelled' },
};

interface InlineApprovalCardProps extends ApprovalAnswerProps {
  /** True while the owning run is actively streaming; gates cancel confirmation. */
  readonly isStreaming?: boolean;
}

export function InlineApprovalCard({ isStreaming, ...props }: InlineApprovalCardProps) {
  const { t } = useTranslation();
  const { approval } = props;
  const answer = useApprovalAnswer(props);
  const baseId = useId();
  const titleId = `${baseId}-title`;
  const descriptionId = `${baseId}-question`;
  const frame = {
    titleId,
    descriptionId,
    dataAttributes: { 'data-approval-token': approval.token },
  };
  const closed = isTerminal(approval) || answer.outcome !== undefined;

  if (approval.kind !== 'approval') {
    return (
      <QuestionCard
        {...frame}
        icon={<MessageSquareText aria-hidden="true" className="size-5 text-accent-text" />}
        title={t('approval.frame.input')}
        description={approvalQuestion(approval, t)}
      >
        {closed ? (
          <ClosedReceipt approval={approval} answer={answer} />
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

  const destructive = isDestructiveApproval(approval);
  const { title, codeName } = headingOf(approval);
  return (
    <QuestionCard
      {...frame}
      compact
      icon={
        destructive ? (
          <TriangleAlert aria-hidden="true" className="size-4 shrink-0 text-danger" />
        ) : (
          <ShieldCheck aria-hidden="true" className="size-4 shrink-0 text-warning" />
        )
      }
      title={title ?? t('approval.frame.approval')}
      caption={codeName}
      action={
        closed ? undefined : (
          <CancelRun answer={answer} isStreaming={isStreaming} className="text-text-muted" />
        )
      }
      variant={destructive ? 'destructive' : 'default'}
    >
      <div id={descriptionId}>
        <ApprovalValues approval={approval} />
      </div>
      {closed ? (
        <ClosedReceipt approval={approval} answer={answer} />
      ) : (
        <ApprovalAnswers approval={approval} answer={answer} />
      )}
    </QuestionCard>
  );
}

/** The title the tool's server declares, with the tool's code name under it to say whose title it
 *  is; without one, the code name alone; neither when the approval names no tool. */
function headingOf(approval: Approval): { title?: string; codeName?: string } {
  const tool = approval.presentation?.params.tool ?? '';
  const title = approval.title ?? '';
  if (title === '' || title === tool) return tool === '' ? {} : { title: tool };
  return tool === '' ? { title } : { title, codeName: tool };
}

interface CancelRunProps {
  readonly answer: ApprovalAnswer;
  readonly isStreaming: boolean | undefined;
  readonly className?: string;
}

function CancelRun({ answer, isStreaming, className }: CancelRunProps) {
  const { t } = useTranslation();
  return (
    <CancelControl
      isStreaming={isStreaming}
      disabled={answer.busy}
      labels={{
        cancel: t('approval.card.cancel'),
        confirm: t('approval.card.confirmCancel'),
        yes: t('approval.card.confirmCancelYes'),
        no: t('approval.card.confirmCancelNo'),
      }}
      onCancel={() => {
        answer.submit('cancel');
      }}
      className={className}
    />
  );
}

interface ClosedReceiptProps {
  readonly approval: Approval;
  readonly answer: ApprovalAnswer;
}

function ClosedReceipt({ approval, answer }: ClosedReceiptProps) {
  const { t } = useTranslation();
  if (isTerminal(approval) || answer.outcome === undefined) {
    return <QuestionReceipt tone="warning" label={t('approval.terminal.expired')} announce />;
  }
  const receipt = RECEIPTS[answer.outcome];
  const summary =
    answer.outcome === 'answered' && answer.given !== ''
      ? [{ label: t('approval.card.freeText'), value: answer.given }]
      : [];
  return <QuestionReceipt tone={receipt.tone} label={t(receipt.key)} summary={summary} />;
}
