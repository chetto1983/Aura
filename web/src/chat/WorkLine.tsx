import { useId, useRef } from 'react';
import { ChevronRight } from 'lucide-react';
import { useAuiState } from '@assistant-ui/react';
import { useTranslation } from 'react-i18next';
import { ToolCallReceipts } from '../questions/ToolCallReceipts';
import { isDisplayPayload } from './displays/types';
import { formatElapsed, useElapsed } from './durationFormat';
import { isMcpViewDescriptor } from './mcpapps/hostProtocol';
import { ReasoningPill } from './ReasoningPill';
import { ToolActivityCard } from './ToolActivityCard';
import { workRun, type WorkMessage, type WorkPart, type WorkRun } from './toolGrouping';
import { useToolLabel } from './toolLabel';
import { summarizeArgs } from './toolSummary';
import { collapseKeepingFocus, useWorkOpen } from './workOpen';
import { isStep, stepStatus, workSummary, type WorkSummary } from './workSummary';

// WorkLine — a turn's work as one line that opens (spec 2026-12-22 §A turn's work in one line).
// The run's first part draws all of it, its other parts draw nothing. A run of one step is that
// step's row with no line above it; the row stays in place when a second step brings the line.

/** A reasoning or tool part of the thread: its run when it leads one, else nothing. */
export function WorkSlot() {
  const run = useAuiState((s) => {
    const part = s.message.parts.indexOf(s.part);
    const messages = s.thread.messages as unknown as readonly WorkMessage[];
    const found = workRun(messages, s.message.index, part);
    return found?.lead.message === s.message.index && found.lead.part === part ? found : null;
  });
  return run === null ? null : <WorkRunView run={run} />;
}

/** The run's steps with the keys their open state is kept under. */
function keyedSteps(run: WorkRun): { readonly key: string; readonly part: WorkPart }[] {
  const seen = new Map<string, number>();
  return run.parts.filter(isStep).map((part) => {
    // A call id can come back in a later round, and a reasoning part has none.
    const name = part.type === 'tool-call' ? (part.toolCallId ?? '') : 'reasoning';
    const nth = seen.get(name) ?? 0;
    seen.set(name, nth + 1);
    return { key: `${run.key}:${name}#${String(nth)}`, part };
  });
}

function WorkStep({ part, openKey }: { readonly part: WorkPart; readonly openKey: string }) {
  if (part.type === 'reasoning') {
    return (
      <ReasoningPill
        openKey={openKey}
        text={part.text ?? ''}
        durationMs={part.durationMs}
        startedAt={part.startedAt}
        finishedAt={part.finishedAt}
        isRunning={part.status?.type === 'running'}
      />
    );
  }
  const display = isDisplayPayload(part.display) ? part.display : undefined;
  const mcpView = isMcpViewDescriptor(part.mcpView) ? part.mcpView : undefined;
  return (
    <ToolActivityCard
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
      {...(part.startedAt !== undefined ? { startedAt: part.startedAt } : {})}
      {...(part.finishedAt !== undefined ? { finishedAt: part.finishedAt } : {})}
      {...(display !== undefined ? { display } : {})}
      {...(mcpView !== undefined ? { mcpView } : {})}
    />
  );
}

/** The step the line shows under itself: the one still running, else the latest. */
function CurrentStep({ parts }: { readonly parts: readonly WorkPart[] }) {
  const { t } = useTranslation();
  const toolLabel = useToolLabel();
  const steps = parts.filter(isStep);
  const current =
    steps.findLast((part) => part.type === 'tool-call' && stepStatus(part) === 'running') ??
    steps.at(-1);
  if (current === undefined) return null;
  const name = current.toolName ?? '';
  const label = current.type === 'reasoning' ? t('chat.reasoning.label') : toolLabel(name);
  const detail = summarizeArgs(name, current.argsText ?? '');
  return (
    <p data-testid="work-current" className="truncate ps-6 text-[0.75rem] text-text-faint">
      {detail === '' ? label : `${label}: ${detail}`}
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
    // History keeps no tool times: it says the steps without a duration.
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

function WorkRunView({ run }: { readonly run: WorkRun }) {
  const [open, toggle] = useWorkOpen(`line:${run.key}`);
  const listId = useId();
  const trigger = useRef<HTMLButtonElement | null>(null);
  const steps = keyedSteps(run);
  const summary = workSummary(run.parts, run);
  const single = steps.length === 1;
  const lined = steps.length > 1;
  return (
    <div data-testid="work-run">
      {lined ? (
        <div data-testid="work-line">
          <button
            ref={trigger}
            type="button"
            onClick={() => {
              collapseKeepingFocus(open, listId, trigger.current, toggle);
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
        hidden={!single && !open}
        data-testid="work-steps"
        className={lined ? 'ms-2 border-s border-border ps-3' : undefined}
      >
        {steps.map(({ key, part }) => (
          <WorkStep key={key} openKey={key} part={part} />
        ))}
      </div>
      <ToolCallReceipts
        toolCallIds={run.parts.flatMap((part) => (part.toolCallId ? [part.toolCallId] : []))}
      />
    </div>
  );
}
