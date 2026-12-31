import { memo, useId, useRef, useState } from 'react';
import { ChevronRight } from 'lucide-react';
import { useAuiState } from '@assistant-ui/react';
import { useTranslation } from 'react-i18next';
import { ToolCallReceipts } from '../questions/ToolCallReceipts';
import { browserWords, callSite, cardLine } from './browser/liveBrowserSession';
import { isDisplayPayload } from './displays/types';
import { formatElapsed, useElapsed } from './durationFormat';
import { isMcpViewDescriptor } from './mcpapps/hostProtocol';
import { ReasoningPill } from './ReasoningPill';
import { ToolActivityCard } from './ToolActivityCard';
import { sameRun, workStep, type WorkMessage, type WorkPart, type WorkRun } from './toolGrouping';
import { useToolLabel } from './toolLabel';
import { stepWords } from './stepWords';
import { showNearest } from './useHeldCard';
import { collapseKeepingFocus, useLineOpen } from './workOpen';
import { isRow, stepStatus, workSummary, type WorkSummary } from './workSummary';

// WorkLine — a turn's work as one line that opens (spec 2026-12-22 §A turn's work in one line).
// The message a run begins in draws all of it. A single call is its row with no line above it, and
// so is reasoning with no call; the rows stay in place when a line comes.

/** The run this message begins at a part. A frame that left it as it was draws nothing again. */
export function WorkGroup({ index }: { readonly index: number }) {
  const [keepSame] = useState(() => {
    let last: WorkRun | null = null;
    return (next: WorkRun | null) => {
      if (last === null || next === null || !sameRun(last, next)) last = next;
      return last;
    };
  });
  const run = useAuiState((s) =>
    keepSame(
      workStep(s.thread.messages as unknown as readonly WorkMessage[], s.message.index, index)
        ?.run ?? null,
    ),
  );
  return run === null ? null : <WorkRunView run={run} />;
}

interface WorkStepRowProps {
  readonly part: WorkPart;
  readonly openKey: string;
  /** Beside calls reasoning says no time: the history's is that of the whole turn, them included. */
  readonly besideCalls: boolean;
}

function WorkStepRow({ part, openKey, besideCalls }: WorkStepRowProps) {
  const site = useCallSite(part);
  if (part.type === 'reasoning') {
    return (
      <ReasoningPill
        openKey={openKey}
        text={part.text ?? ''}
        durationMs={besideCalls ? undefined : part.durationMs}
        startedAt={besideCalls ? undefined : part.startedAt}
        finishedAt={part.finishedAt}
        isRunning={part.status?.type === 'running'}
      />
    );
  }
  const display = isDisplayPayload(part.display) ? part.display : undefined;
  const mcpView = isMcpViewDescriptor(part.mcpView) ? part.mcpView : undefined;
  return (
    <ToolActivityCard
      site={site}
      openKey={openKey}
      toolName={part.toolName ?? ''}
      partStatus={part.status as never}
      {...(part.argsText !== undefined ? { argsText: part.argsText } : {})}
      {...(typeof part.result === 'string' ? { result: part.result } : {})}
      {...(part.isError !== undefined ? { isError: part.isError } : {})}
      {...(part.refused === true ? { refused: true } : {})}
      {...(part.held === true ? { held: true } : {})}
      {...(part.outcomeUnknown === true ? { outcomeUnknown: true } : {})}
      {...(part.awaitingInput === true ? { awaitingInput: true } : {})}
      {...(part.answered === true ? { answered: true } : {})}
      {...(part.edits !== undefined ? { edits: part.edits } : {})}
      {...(part.startedAt !== undefined ? { startedAt: part.startedAt } : {})}
      {...(part.finishedAt !== undefined ? { finishedAt: part.finishedAt } : {})}
      {...(display !== undefined ? { display } : {})}
      {...(mcpView !== undefined ? { mcpView } : {})}
    />
  );
}

/** The site of a browser call, which the thread knows and the call may not; else ''. */
function useCallSite(part: WorkPart | undefined): string {
  return useAuiState((s) =>
    browserWords(part?.toolName ?? '') === null
      ? ''
      : callSite(s.thread.messages, part?.toolCallId ?? ''),
  );
}

/** What goes on under the closed line: the call that runs, else the model thinks. */
function CurrentStep({ parts }: { readonly parts: readonly WorkPart[] }) {
  const { t } = useTranslation();
  const toolLabel = useToolLabel();
  const call = parts.findLast(
    (part) => part.type === 'tool-call' && stepStatus(part) === 'running',
  );
  const site = useCallSite(call);
  const browser = browserWords(call?.toolName ?? '');
  return (
    <p data-testid="work-current" className="truncate ps-6 text-[0.75rem] text-text-faint">
      {browser === null
        ? stepWords(call, t('chat.reasoning.label'), toolLabel)
        : t(cardLine(browser, site), { site })}
    </p>
  );
}

const OUTCOMES = [
  ['failed', 'text-danger'],
  ['unknown', 'text-warning'],
  ['refused', 'text-text-muted'],
  ['notRun', 'text-text-muted'],
] as const;

function LineText({ summary }: { readonly summary: WorkSummary }) {
  const { t, i18n } = useTranslation();
  const { state, startedAt, finishedAt } = summary;
  const running = state === 'running';
  const elapsed = useElapsed(running ? startedAt : undefined, undefined, running);
  const segments: { readonly text: string; readonly tone?: string; readonly ticking?: boolean }[] =
    [];
  if (state === 'running') {
    segments.push({ text: t('chat.work.running') });
    if (elapsed !== null) segments.push({ text: elapsed, ticking: true });
  } else if (state === 'waiting') {
    segments.push({ text: t('chat.work.waiting') });
    segments.push({ text: t('chat.work.waitingYou'), tone: 'text-warning' });
  } else {
    // After a page reload no call has a time: the line says the steps without a duration.
    if (startedAt !== undefined && finishedAt !== undefined && finishedAt > startedAt) {
      const language = i18n.resolvedLanguage ?? i18n.language;
      const duration = formatElapsed(finishedAt - startedAt, language, t);
      segments.push({ text: t('chat.work.done', { duration }) });
    }
    segments.push({ text: t('chat.work.steps', { count: summary.steps }) });
  }
  for (const [outcome, tone] of OUTCOMES) {
    const count = summary[outcome];
    if (count > 0) segments.push({ text: t(`chat.work.${outcome}`, { count }), tone });
  }
  return (
    <span className="min-w-0 text-[0.875rem] tabular-nums">
      {segments.map(({ text, tone, ticking }, i) => (
        <span key={i} aria-hidden={ticking}>
          {i > 0 ? <span className="text-text-faint"> · </span> : null}
          <span className={tone}>{text}</span>
        </span>
      ))}
    </span>
  );
}

const WorkRunView = memo(function WorkRunView({ run }: { readonly run: WorkRun }) {
  const summary = workSummary(run);
  const rows = run.parts.flatMap((part, i) =>
    isRow(part) ? [{ part, key: run.keys[i] ?? '' }] : [],
  );
  const besideCalls = summary.steps > 0;
  const lined = besideCalls && (rows.length > 1 || run.stoppedAfterWork);
  const [open, toggle] = useLineOpen(
    rows.map(({ key }) => key),
    lined,
  );
  const listId = useId();
  const trigger = useRef<HTMLButtonElement | null>(null);
  const drawn = useRef<HTMLDivElement | null>(null);
  return (
    <div ref={drawn} data-testid="work-run">
      {lined ? (
        <div data-testid="work-line">
          <button
            ref={trigger}
            type="button"
            onClick={() => {
              collapseKeepingFocus(open, listId, trigger.current, toggle);
              // The last line of a thread opens below the fold. Once drawn, by hand only: rows that
              // arrive in an open line must not move the thread.
              if (open) return;
              requestAnimationFrame(() => {
                if (drawn.current !== null) showNearest(drawn.current);
              });
            }}
            aria-expanded={open}
            aria-controls={listId}
            data-required-touch-target
            className="flex min-h-[32px] w-full items-center gap-2 rounded-md text-start text-text-muted outline-none hover:text-text focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:min-h-[44px]"
          >
            <ChevronRight
              aria-hidden="true"
              className={`size-4 shrink-0 transition-transform motion-reduce:transition-none ${open ? 'rotate-90' : ''}`}
            />
            <LineText summary={summary} />
          </button>
          {summary.state === 'running' && !open ? <CurrentStep parts={run.parts} /> : null}
        </div>
      ) : null}
      <div
        id={listId}
        hidden={lined && !open}
        data-testid="work-steps"
        className={lined ? 'ms-2 border-s border-border ps-3' : undefined}
      >
        {rows.map(({ key, part }) => (
          <WorkStepRow key={key} openKey={key} part={part} besideCalls={besideCalls} />
        ))}
      </div>
      <ToolCallReceipts
        toolCallIds={run.parts.flatMap((part) => (part.toolCallId ? [part.toolCallId] : []))}
      />
    </div>
  );
});
