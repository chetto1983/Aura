import { useEffect, useId, useLayoutEffect, useRef, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { Check, ChevronDown, Clock, Minus, X, type LucideIcon } from 'lucide-react';
import { CARD_FOCUS_ATTRIBUTE } from '../chat/useApprovalFocus';
import { LEAD_CARD_ATTRIBUTE, showTop } from '../chat/useHeldCard';
import { FailedAnswer } from './ApprovalAnswers';
import { AnswerReceipt, ApprovalFrame, CancelRun } from './ApprovalFrame';
import {
  waits,
  type ApprovalGroup,
  type ApprovalLine,
  type ThreadApprovalGroup,
} from './approvalGroup';
import { approvalHeading } from './approvalQuestion';
import { isDestructiveApproval, outcomeWords, type AnswerOutcome } from './approvalState';
import { dropRead, useMessageEdit } from './messageEdits';
import { OpenApproval } from './OpenApproval';
import { useOpeningPause } from './openingPause';
import { outcomeOf, useApprovalAnswer, type ApprovalAnswerProps } from './useApprovalAnswer';
import { useCorrectedAnswer } from './useCorrectedAnswer';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

type Lifecycle = Omit<ApprovalAnswerProps, 'approval' | 'correction'>;

interface ApprovalGroupCardProps extends Lifecycle {
  readonly group: ApprovalGroup;
  readonly onDecided: ThreadApprovalGroup['decided'];
  readonly onCancelled: (token: string) => void;
  readonly onToggle: (token: string) => void;
  /** The thread holds this card in view, at its open line. */
  readonly lead: boolean;
  /** True while the owning run is actively streaming; gates cancel confirmation. */
  readonly isStreaming?: boolean;
}

/**
 * The approvals waiting in the thread (spec 2026-12-22). One is a card with its values and its
 * answers; several are a card with a line each, one open at a time. It is one tree for both, so
 * an approval that joins while another is being answered, or replied to, remounts nothing.
 */
export function ApprovalGroupCard(props: ApprovalGroupCardProps) {
  const { lines } = props.group;
  const first = lines.find(waits) ?? lines[0];
  return first === undefined ? null : <GroupCard {...props} first={first} />;
}

function GroupCard({
  group,
  first,
  onDecided,
  onCancelled,
  onToggle,
  lead,
  isStreaming,
  onResolutionStarted,
  onResolutionFailed,
  onResolved,
  isStopping,
}: ApprovalGroupCardProps & { readonly first: ApprovalLine }) {
  const { t } = useTranslation();
  const { lines, open, opened, shown, held } = group;
  const baseId = useId();
  const rested = useOpeningPause(shown);
  // The answers come back under the pointer that pressed Save or Cancel.
  const [closings, setClosings] = useState(0);
  const settled = useOpeningPause(closings);
  const writing = useMessageEdit(open ?? '').draft !== undefined;
  const [answering, setAnswering] = useState(0);
  const cancel = useApprovalAnswer({
    approval: first.approval,
    onResolutionStarted: (attempt) => {
      for (const line of lines) dropRead(line.approval.token);
      return onResolutionStarted?.(attempt);
    },
    onResolutionFailed,
    onResolved: (resolution) => {
      onCancelled(resolution.approval.token);
      return onResolved?.(resolution);
    },
  });
  const openLine = useRef<HTMLButtonElement>(null);
  const placed = useRef(shown);
  useLayoutEffect(() => {
    if (placed.current === shown) return;
    placed.current = shown;
    // The line above closes as this one opens, and takes a tall one's top out of sight.
    if (openLine.current !== null) showTop(openLine.current);
  }, [shown]);
  const focused = useRef(opened);
  useEffect(() => {
    if (focused.current === opened) return;
    focused.current = opened;
    openLine.current?.focus({ preventScroll: true });
  }, [opened]);

  const answers: Lifecycle = {
    onResolutionStarted: (attempt) => {
      setAnswering((count) => count + 1);
      cancel.dismissError();
      return onResolutionStarted?.(attempt);
    },
    onResolutionFailed: (attempt) => {
      setAnswering((count) => count - 1);
      return onResolutionFailed?.(attempt);
    },
    onResolved: (resolution) => {
      setAnswering((count) => count - 1);
      const { approval } = resolution;
      const outcome = outcomeOf(resolution);
      if (outcome === 'cancelled') onCancelled(approval.token);
      else {
        const state =
          outcome === 'declined' || outcome === 'stopping' ? outcome : ('approved' as const);
        onDecided(approval, state, resolution.outcome === 'pending');
      }
      return onResolved?.(resolution);
    },
    isStopping,
  };

  const grouped = lines.length > 1;
  const asked = lines.some(waits) ? lines.filter(waits) : lines;
  const panelId = (index: number) => `${baseId}-${String(index)}-question`;
  const marks = (token: string) => ({
    'data-approval-token': token,
    ...(lead ? { [LEAD_CARD_ATTRIBUTE]: '' } : {}),
  });
  const heading = grouped
    ? {
        title: t('approval.group.title', { count: lines.length }),
        caption: t('approval.group.progress', {
          done: lines.filter((line) => !waits(line)).length,
          total: lines.length,
        }),
      }
    : {
        ...approvalHeading(first.approval, t),
        descriptionId: panelId(0),
        dataAttributes: marks(first.approval.token),
      };
  return (
    <ApprovalFrame
      {...heading}
      titleId={`${baseId}-title`}
      destructive={lines.some((line) => waits(line) && isDestructiveApproval(line.approval))}
      messages={asked.every((line) => line.approval.message !== undefined)}
      action={
        !lines.some(waits) ? undefined : (
          <CancelRun
            answer={cancel}
            isStreaming={isStreaming}
            disabled={!rested || !settled || writing || answering > 0}
            className="text-text-muted"
          />
        )
      }
    >
      <div
        {...(grouped ? { role: 'list' } : {})}
        className={cn('flex flex-col', grouped && 'divide-y divide-border')}
      >
        {lines.map((line, index) => {
          const { token } = line.approval;
          const isOpen = token === open;
          return (
            <GroupLine
              key={token}
              {...answers}
              line={line}
              grouped={grouped}
              held={held}
              open={isOpen}
              marks={grouped && isOpen ? marks(token) : undefined}
              panelId={panelId(index)}
              toggleRef={isOpen ? openLine : undefined}
              onToggle={onToggle}
              rested={rested}
              armed={rested && settled && !cancel.busy}
              onFieldsClosed={() => {
                setClosings((count) => count + 1);
              }}
            />
          );
        })}
      </div>
      <FailedAnswer error={cancel.error} />
      <AnswerReceipt approval={first.approval} outcome={cancel.outcome} given="" />
    </ApprovalFrame>
  );
}

interface GroupLineProps extends Lifecycle {
  readonly line: ApprovalLine;
  /** False for an approval alone in its card, which has no line of its own to open. */
  readonly grouped: boolean;
  /** What was approved in the card has not run yet. */
  readonly held: boolean;
  readonly open: boolean;
  readonly marks: Readonly<Record<`data-${string}`, string>> | undefined;
  readonly panelId: string;
  readonly toggleRef: RefObject<HTMLButtonElement | null> | undefined;
  readonly onToggle: (token: string) => void;
  /** The pause after the line opened is over. */
  readonly rested: boolean;
  /** Its answers may be given. */
  readonly armed: boolean;
  readonly onFieldsClosed: () => void;
}

function GroupLine({
  line,
  grouped,
  held,
  open,
  marks,
  panelId,
  toggleRef,
  onToggle,
  rested,
  armed,
  onFieldsClosed,
  ...lifecycle
}: GroupLineProps) {
  const { t } = useTranslation();
  const given = useCorrectedAnswer({ ...lifecycle, approval: line.approval });
  const { answer } = given;
  // A poll can drop the row before its own answer comes back: until then it is not gone.
  const state = line.state === 'gone' && answer.busy ? 'waiting' : line.state;
  const waiting = state === 'waiting';
  const approval = waiting ? given.corrected : line.approval;
  const { title, caption } = approvalHeading(approval, t);
  return (
    <div {...(grouped ? { role: 'listitem' } : {})} {...marks}>
      {grouped ? (
        <LineToggle
          approval={approval}
          title={title}
          state={state}
          held={held}
          open={open}
          panelId={panelId}
          toggleRef={toggleRef}
          onToggle={onToggle}
        />
      ) : null}
      {open ? (
        <div className={cn('flex flex-col gap-2', grouped && 'pb-2')}>
          {grouped && caption !== undefined ? (
            <p className="text-xs wrap-anywhere text-text-muted">{caption}</p>
          ) : null}
          <OpenApproval
            approval={line.approval}
            given={given}
            panelId={panelId}
            waiting={waiting}
            rested={rested}
            armed={armed}
            onFieldsClosed={onFieldsClosed}
          />
          {grouped && !waiting ? null : (
            <AnswerReceipt
              approval={approval}
              outcome={answer.outcome && (STOP_OUTCOMES[state] ?? answer.outcome)}
              given={answer.given}
            />
          )}
        </div>
      ) : waiting ? (
        <FailedAnswer error={answer.error} />
      ) : null}
    </div>
  );
}

/** What Stop has made of an answer since it was given. */
const STOP_OUTCOMES: Partial<Record<ApprovalLine['state'], AnswerOutcome>> = {
  stopping: 'stopping',
  unsettled: 'stopping',
  cancelled: 'cancelled',
};

const STATES: Record<
  ApprovalLine['state'],
  { readonly icon: LucideIcon; readonly tone: string; readonly label?: string }
> = {
  waiting: { icon: Clock, tone: 'text-warning' },
  approved: { icon: Check, tone: 'text-success', label: 'approval.group.approved' },
  stopping: { icon: Check, tone: 'text-success', label: 'approval.group.approved' },
  unsettled: { icon: Check, tone: 'text-success', label: 'approval.group.approved' },
  declined: { icon: X, tone: 'text-text-muted', label: 'approval.group.declined' },
  gone: { icon: Minus, tone: 'text-text-muted', label: 'approval.group.gone' },
  cancelled: { icon: Minus, tone: 'text-text-muted', label: 'approval.group.cancelled' },
};

interface LineToggleProps
  extends
    ApprovalLine,
    Pick<GroupLineProps, 'held' | 'open' | 'panelId' | 'toggleRef' | 'onToggle'> {
  readonly title: string;
}

function LineToggle({
  approval,
  title,
  state,
  held,
  open,
  panelId,
  toggleRef,
  onToggle,
}: LineToggleProps) {
  const { t } = useTranslation();
  const { icon: Icon, tone, label: word } = STATES[state];
  const outcome = state === 'approved' ? (held ? 'held' : 'answered') : state;
  const label =
    approval.message !== undefined && (outcome === 'answered' || outcome === 'declined')
      ? outcomeWords(approval, outcome)
      : word;
  const waitsForOthers = approval.message !== undefined && outcome === 'held';
  const subject = approval.message?.subject ?? '';
  return (
    <Button
      ref={toggleRef}
      type="button"
      variant="ghost"
      aria-expanded={open}
      {...{ [CARD_FOCUS_ATTRIBUTE]: '' }}
      {...(open ? { 'aria-controls': panelId } : {})}
      onClick={() => {
        onToggle(approval.token);
      }}
      // The focus comes here when the line before is decided. With Enter still held from that
      // answer, the browser would work this line at every repeat.
      onKeyDown={(event) => {
        if (event.key === 'Enter' && event.repeat) event.preventDefault();
      }}
      className="w-full px-1 text-start whitespace-normal"
    >
      <Icon aria-hidden="true" className={cn('size-4', tone)} />
      <span className="flex min-w-0 grow flex-col text-[0.8125rem] font-normal">
        <span className="flex items-baseline gap-2">
          <span className="font-medium wrap-anywhere">{title}</span>
          {/* It gives way to the outcome: a line that grew would move the thread under the reader. */}
          <span className="min-w-16 flex-1 truncate text-text-muted">{approval.recipients}</span>
        </span>
        {/* Two messages to one person differ only here. Open, the line shows it among its values. */}
        {open || subject === '' ? null : (
          <span className="truncate text-text-muted">{subject}</span>
        )}
        {/* Too long for the outcome's place at the end of the line. */}
        {waitsForOthers ? (
          <span className="text-xs wrap-anywhere text-text-muted">
            {t(outcomeWords(approval, 'held'))}
          </span>
        ) : null}
      </span>
      {label === undefined || waitsForOthers ? null : (
        <span className="shrink-0 text-xs font-normal text-text-muted">{t(label)}</span>
      )}
      <ChevronDown
        aria-hidden="true"
        className={cn('size-4 text-text-muted', open && 'rotate-180')}
      />
    </Button>
  );
}
