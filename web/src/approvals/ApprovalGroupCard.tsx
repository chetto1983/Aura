import { useEffect, useId, useLayoutEffect, useRef, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { Check, ChevronDown, Clock, Minus, X, type LucideIcon } from 'lucide-react';
import { CARD_FOCUS_ATTRIBUTE } from '../chat/useApprovalFocus';
import { LEAD_CARD_ATTRIBUTE, showTop } from '../chat/useHeldCard';
import { ApprovalAnswers, CardAlert, FailedAnswer } from './ApprovalAnswers';
import { AnswerReceipt, ApprovalFrame, CancelRun } from './ApprovalFrame';
import { waits, type ApprovalGroup, type ApprovalLine } from './approvalGroup';
import { approvalHeading } from './approvalQuestion';
import { decidedWords, isDestructiveApproval } from './approvalState';
import { ApprovalValues } from './ApprovalValues';
import { EditButton, MessageFieldsEditor } from './MessageFieldsEditor';
import { dropRead, openEdit, useMessageEdit, withTexts } from './messageEdits';
import { useOpeningPause } from './openingPause';
import { outcomeOf, useApprovalAnswer, type ApprovalAnswerProps } from './useApprovalAnswer';
import type { Approval } from './useApprovals';
import { useEditFocus } from './useEditFocus';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

type Lifecycle = Omit<ApprovalAnswerProps, 'approval' | 'correction'>;

interface ApprovalGroupCardProps extends Lifecycle {
  readonly group: ApprovalGroup;
  readonly onDecided: (approval: Approval, state: 'approved' | 'declined') => void;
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
}: ApprovalGroupCardProps & { readonly first: ApprovalLine }) {
  const { t } = useTranslation();
  const { lines, open, opened, shown } = group;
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
      onResolutionStarted?.(attempt);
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
      dropRead(attempt.approval.token);
      cancel.dismissError();
      onResolutionStarted?.(attempt);
    },
    onResolutionFailed: (attempt) => {
      setAnswering((count) => count - 1);
      return onResolutionFailed?.(attempt);
    },
    onResolved: (resolution) => {
      setAnswering((count) => count - 1);
      const { approval, action } = resolution;
      const outcome = outcomeOf(resolution.outcome, action);
      if (outcome === 'cancelled') onCancelled(approval.token);
      else onDecided(approval, outcome === 'answered' ? 'approved' : 'declined');
      return onResolved?.(resolution);
    },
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
  const edit = useMessageEdit(line.approval.token);
  const { whole = {}, saved } = edit;
  const corrected = withTexts(line.approval, whole, saved);
  const answer = useApprovalAnswer({
    ...lifecycle,
    approval: line.approval,
    correction: corrected === line.approval ? undefined : { approval: corrected, edits: saved },
  });
  // A poll can drop the row before its own answer comes back: until then it is not gone.
  const state = line.state === 'gone' && answer.busy ? 'waiting' : line.state;
  const waiting = state === 'waiting';
  const approval = waiting ? (answer.sent ?? corrected) : line.approval;
  const writing = waiting && !answer.busy && edit.draft !== undefined;
  const { panel, pencil, moves } = useEditFocus(writing);
  const { title, caption } = approvalHeading(approval, t);
  return (
    <div {...(grouped ? { role: 'listitem' } : {})} {...marks}>
      {grouped ? (
        <LineToggle
          approval={approval}
          title={title}
          state={state}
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
          <div id={panelId} ref={panel}>
            {writing ? (
              <MessageFieldsEditor
                approval={line.approval}
                edit={edit}
                onClosed={() => {
                  moves();
                  onFieldsClosed();
                }}
              />
            ) : (
              <ApprovalValues approval={approval} />
            )}
          </div>
          {waiting && edit.failed ? <CardAlert>{t('approval.edit.loadError')}</CardAlert> : null}
          {waiting ? (
            <ApprovalAnswers
              approval={approval}
              answer={answer}
              armed={armed && !writing}
              edit={
                writing || (approval.message?.fields ?? []).length === 0 ? null : (
                  <EditButton
                    ref={pencil}
                    reading={edit.reading}
                    disabled={!rested || answer.busy}
                    onOpen={() => {
                      moves();
                      answer.dismissError();
                      void openEdit(approval.token);
                    }}
                  />
                )
              }
            />
          ) : null}
          {grouped && !waiting ? null : (
            <AnswerReceipt approval={approval} outcome={answer.outcome} given={answer.given} />
          )}
        </div>
      ) : waiting ? (
        <FailedAnswer error={answer.error} />
      ) : null}
    </div>
  );
}

const STATES: Record<
  ApprovalLine['state'],
  { readonly icon: LucideIcon; readonly tone: string; readonly label?: string }
> = {
  waiting: { icon: Clock, tone: 'text-warning' },
  approved: { icon: Check, tone: 'text-success', label: 'approval.group.approved' },
  declined: { icon: X, tone: 'text-text-muted', label: 'approval.group.declined' },
  gone: { icon: Minus, tone: 'text-text-muted', label: 'approval.group.gone' },
  cancelled: { icon: Minus, tone: 'text-text-muted', label: 'approval.group.gone' },
};

interface LineToggleProps
  extends ApprovalLine, Pick<GroupLineProps, 'open' | 'panelId' | 'toggleRef' | 'onToggle'> {
  readonly title: string;
}

function LineToggle({
  approval,
  title,
  state,
  open,
  panelId,
  toggleRef,
  onToggle,
}: LineToggleProps) {
  const { t } = useTranslation();
  const { icon: Icon, tone, label: word } = STATES[state];
  const label =
    word !== undefined && (state === 'approved' || state === 'declined')
      ? decidedWords(approval, state, word)
      : word;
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
      </span>
      {label === undefined ? null : (
        <span className="shrink-0 text-xs font-normal text-text-muted">{t(label)}</span>
      )}
      <ChevronDown
        aria-hidden="true"
        className={cn('size-4 text-text-muted', open && 'rotate-180')}
      />
    </Button>
  );
}
