import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { MessageSquareText, ShieldCheck, TriangleAlert } from 'lucide-react';
import { CancelControl } from '../questions/CancelControl';
import { QuestionCard, type QuestionCardProps } from '../questions/QuestionCard';
import { QuestionReceipt, type ReceiptTone } from '../questions/QuestionReceipt';
import { decidedWords } from './approvalState';
import type { ApprovalAnswer } from './useApprovalAnswer';
import type { Approval } from './useApprovals';

// The parts the cards of a paused run share: the approval's compact frame (spec 2026-12-22), its
// Cancel run, and what it says once closed.

interface ApprovalFrameProps extends Pick<
  QuestionCardProps,
  'titleId' | 'descriptionId' | 'title' | 'caption' | 'action' | 'dataAttributes'
> {
  readonly destructive: boolean;
  /** Everything it asks about is a message: it is drawn as a question is. */
  readonly messages: boolean;
  readonly children: ReactNode;
}

export function ApprovalFrame({ destructive, messages, ...card }: ApprovalFrameProps) {
  const { t } = useTranslation();
  return (
    <QuestionCard
      {...card}
      compact
      icon={
        destructive ? (
          <TriangleAlert
            role="img"
            aria-label={t('approval.frame.destructive')}
            className="size-4 shrink-0 text-danger"
          />
        ) : messages ? (
          <MessageSquareText aria-hidden="true" className="size-4 shrink-0 text-accent-text" />
        ) : (
          <ShieldCheck aria-hidden="true" className="size-4 shrink-0 text-warning" />
        )
      }
      variant={destructive ? 'destructive' : 'default'}
    />
  );
}

interface CancelRunProps {
  readonly answer: ApprovalAnswer;
  readonly isStreaming: boolean | undefined;
  readonly disabled?: boolean;
  readonly className?: string;
}

export function CancelRun({ answer, isStreaming, disabled = false, className }: CancelRunProps) {
  const { t } = useTranslation();
  return (
    <CancelControl
      isStreaming={isStreaming}
      disabled={disabled || answer.busy}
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

interface Receipt {
  readonly tone: ReceiptTone;
  readonly key: string;
}

const RECEIPTS: Record<NonNullable<ApprovalAnswer['outcome']>, Receipt> = {
  answered: { tone: 'success', key: 'approval.card.answered' },
  declined: { tone: 'neutral', key: 'approval.card.declined' },
  cancelled: { tone: 'danger', key: 'approval.card.cancelled' },
};

interface AnswerReceiptProps extends Pick<ApprovalAnswer, 'outcome' | 'given'> {
  readonly approval: Approval;
}

/** How a request ended here. */
export function AnswerReceipt({ approval, outcome, given }: AnswerReceiptProps) {
  const { t } = useTranslation();
  if (outcome === undefined) return null;
  const { tone, key } = RECEIPTS[outcome];
  const label =
    outcome === 'cancelled'
      ? key
      : decidedWords(approval, outcome === 'answered' ? 'approved' : 'declined', key);
  const summary =
    outcome === 'answered' && given !== ''
      ? [{ label: t('approval.card.freeText'), value: given }]
      : [];
  return <QuestionReceipt tone={tone} label={t(label)} summary={summary} />;
}

/** A request the server closed: nobody can answer it any more. */
export function ExpiredReceipt() {
  const { t } = useTranslation();
  return <QuestionReceipt tone="warning" label={t('approval.terminal.expired')} announce />;
}
