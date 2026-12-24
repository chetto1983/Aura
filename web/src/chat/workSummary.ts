import type { WorkMessage, WorkPart, WorkRun } from './toolGrouping';
import { toolStatus, type ToolStatus } from './toolStatus';

// workSummary — what a run's closed line says: every outcome that is not a success, so a sent
// mail with no recorded result never reads as work simply done (spec 2026-12-22).

interface WorkTimes {
  readonly startedAt: number | undefined;
  readonly finishedAt: number | undefined;
}

export interface WorkSummary extends WorkTimes {
  readonly state: WorkRun['progress'];
  /** The tool calls. Reasoning comes in several parts live and in one from the history. */
  readonly steps: number;
  readonly failed: number;
  readonly unknown: number;
  readonly refused: number;
  readonly notRun: number;
}

/** What the person sees as a row: a tool call, or reasoning with something to read. */
export function isRow(part: WorkPart): boolean {
  return part.type === 'tool-call' || (part.text ?? '') !== '';
}

export function stepStatus(part: WorkPart): ToolStatus {
  return toolStatus({
    result: typeof part.result === 'string' ? part.result : undefined,
    isError: part.isError,
    refused: part.refused,
    held: part.held,
    outcomeUnknown: part.outcomeUnknown,
    awaitingInput: part.awaitingInput,
    answered: part.answered,
    display: part.display as never,
    partStatus: part.status as never,
  });
}

/** Whether a call of the turn that message `at` ends has run, or may have: a failed one can have
 *  acted, and so can one with no known result. */
export function turnWorked(messages: readonly WorkMessage[], at: number): boolean {
  const upTo = messages.slice(0, at + 1);
  const turn = upTo.slice(upTo.findLastIndex((message) => message.role === 'user') + 1);
  return turn.some((message) =>
    message.parts.some(
      (part) =>
        part.type === 'tool-call' && !['running', 'refused', 'notRun'].includes(stepStatus(part)),
    ),
  );
}

/** When a run began and ended, as far as this tab saw it. */
export function workTimes({ parts, untimed }: WorkRun): WorkTimes {
  if (untimed || parts.some((part) => part.worked === null)) {
    return { startedAt: undefined, finishedAt: undefined };
  }
  const rows = parts.filter(isRow);
  const last = rows.at(-1);
  // Calls made together end in any order; a last one with no end leaves the run without one. The
  // history's reasoning has none, and comes after calls that carry the end of the whole run.
  const ended = last?.finishedAt !== undefined || rows.some((part) => part.worked !== undefined);
  return {
    startedAt: rows[0]?.worked?.startedAt ?? rows[0]?.startedAt,
    finishedAt: ended
      ? Math.max(...rows.map((part) => part.worked?.finishedAt ?? part.finishedAt ?? 0))
      : undefined,
  };
}

export function workSummary(run: WorkRun): WorkSummary {
  const statuses = run.parts.filter((part) => part.type === 'tool-call').map(stepStatus);
  const count = (...wanted: ToolStatus[]) =>
    statuses.filter((status) => wanted.includes(status)).length;
  return {
    // A call made beside one drawn in the thread can outlast the run's own end.
    state: run.progress === 'done' && statuses.includes('running') ? 'running' : run.progress,
    steps: statuses.length,
    failed: count('error'),
    // A cancelled command was stopped after it started, so it may have acted.
    unknown: count('interrupted', 'canceled'),
    refused: count('refused'),
    notRun: count('notRun'),
    ...workTimes(run),
  };
}
