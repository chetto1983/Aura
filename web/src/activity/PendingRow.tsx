import { useContext, useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ChevronDown } from 'lucide-react';
import { Link, useLocation } from 'react-router';
import { focusIsLost } from '../a11y/focusTrap';
import { FailedAnswer } from '../approvals/ApprovalAnswers';
import { AnswerReceipt } from '../approvals/ApprovalFrame';
import { OpenApproval } from '../approvals/OpenApproval';
import { useOpeningPause } from '../approvals/openingPause';
import { useLifecycleOf } from '../approvals/openThread';
import type { AnswerOutcome } from '../approvals/approvalState';
import { outcomeOf } from '../approvals/useApprovalAnswer';
import type { Approval } from '../approvals/useApprovals';
import { useCorrectedAnswer, type CorrectedAnswer } from '../approvals/useCorrectedAnswer';
import { conversationLink } from '../shell/useRoutedSurface';
import { TONE_LED, waitingTitle } from './activityWords';
import { FollowedLinkContext } from './followedLinkContext';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

interface PendingRowProps {
  readonly approval: Approval;
  readonly conversationTitle: string;
  readonly open: boolean;
  readonly onToggle: () => void;
  /** An answer left, and came back refused or lost. */
  readonly onAnswering: (token: string) => void;
  readonly onFailed: (token: string) => void;
  readonly onAnswered: (approval: Approval, outcome: AnswerOutcome) => void;
}

/** A tool approval in Da decidere: its line opens in place on the thread's own card, and its
 *  conversation's title leads to the thread. */
export function PendingRow({
  approval,
  conversationTitle,
  open,
  onToggle,
  onAnswering,
  onFailed,
  onAnswered,
}: PendingRowProps) {
  const { t } = useTranslation();
  const panelId = useId();
  const toggle = useRef<HTMLButtonElement>(null);
  const followed = useContext(FollowedLinkContext);
  const from = useLocation();
  const thread = useLifecycleOf(approval.conversation_id);
  const given = useCorrectedAnswer({
    approval,
    onResolutionStarted: (attempt) => {
      onAnswering(approval.token);
      return thread.onResolutionStarted(attempt);
    },
    onResolutionFailed: (attempt) => {
      onFailed(approval.token);
      return thread.onResolutionFailed(attempt);
    },
    onResolved: (resolution) => {
      onAnswered(resolution.approval, outcomeOf(resolution));
      return thread.onResolved(resolution);
    },
    isStopping: thread.isStopping,
  });
  const { answer, corrected } = given;
  const { error } = answer;
  useEffect(() => {
    // The button that was pressed had it, and was disabled for the answer.
    if (error !== null && focusIsLost()) toggle.current?.focus();
  }, [error]);
  const subject = corrected.message?.subject ?? '';
  return (
    <li className="flex items-start gap-2 py-1">
      <span
        aria-hidden="true"
        className={`mt-[1.125rem] h-2 w-2 shrink-0 rounded-full ${TONE_LED.attention}`}
      />
      <div className="min-w-0 flex-1">
        <Button
          ref={toggle}
          type="button"
          variant="ghost"
          aria-expanded={open}
          {...(open ? { 'aria-controls': panelId } : {})}
          onClick={onToggle}
          // The focus comes here from an answer: Enter still held from it would work the row.
          onKeyDown={(event) => {
            if (event.key === 'Enter' && event.repeat) event.preventDefault();
          }}
          className="w-full justify-between px-0 text-start whitespace-normal"
        >
          <span className="flex min-w-0 flex-col font-normal">
            <span className="line-clamp-2 text-[0.875rem] font-medium wrap-anywhere">
              {waitingTitle(corrected, t)}
            </span>
            {/* Two messages to one person differ only here. Open, it is among the values. */}
            {open || subject === '' ? null : (
              <span className="truncate text-[0.8125rem] text-text-muted">{subject}</span>
            )}
          </span>
          <ChevronDown
            aria-hidden="true"
            className={cn('size-4 text-text-muted', open && 'rotate-180')}
          />
        </Button>
        <Link
          {...conversationLink(approval.conversation_id, from)}
          onClick={followed}
          className="flex min-h-[1.75rem] items-center text-[0.8125rem] wrap-anywhere text-text-muted underline-offset-2 hover:underline pointer-coarse:min-h-[2.875rem] max-md:min-h-[2.875rem]"
        >
          {conversationTitle}
        </Link>
        {open ? (
          <OpenRow approval={approval} given={given} panelId={panelId} />
        ) : (
          <FailedAnswer error={error} />
        )}
      </div>
    </li>
  );
}

/** Mounted as the row opens, which is when its pause starts. */
function OpenRow({
  approval,
  given,
  panelId,
}: {
  readonly approval: Approval;
  readonly given: CorrectedAnswer;
  readonly panelId: string;
}) {
  const rested = useOpeningPause(0);
  // The answers come back under the pointer that pressed Save or Cancel.
  const [closings, setClosings] = useState(0);
  const settled = useOpeningPause(closings);
  const { answer, corrected } = given;
  return (
    // The Save bar of its fields sits on the panel's edge, which has no padding below.
    <div className="flex flex-col gap-2 rounded-lg bg-surface-2 p-2 [--message-bar-bottom:0px]">
      <OpenApproval
        approval={answer.sent ?? approval}
        given={given}
        panelId={panelId}
        waiting={answer.outcome === undefined}
        rested={rested}
        armed={rested && settled}
        onFieldsClosed={() => {
          setClosings((count) => count + 1);
        }}
      />
      <AnswerReceipt approval={corrected} outcome={answer.outcome} given="" />
    </div>
  );
}
