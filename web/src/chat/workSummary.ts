import type { WorkPart } from './toolGrouping';
import { toolStatus, type ToolStatus } from './toolStatus';

// workSummary — what a run's closed line says: every outcome that is not a success, so a sent
// mail with no recorded result never reads as work simply done (spec 2026-12-22).

export interface WorkSummary {
  readonly state: 'running' | 'waiting' | 'done';
  readonly steps: number;
  readonly failed: number;
  readonly unknown: number;
  readonly refused: number;
  readonly notRun: number;
  readonly startedAt: number | undefined;
  readonly finishedAt: number | undefined;
}

/** A step the person sees as a row: a tool call, or reasoning with something to read. */
export function isStep(part: WorkPart): boolean {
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
    display: part.display as never,
    partStatus: part.status as never,
  });
}

export function workSummary(
  parts: readonly WorkPart[],
  run: { readonly messageRunning: boolean; readonly isLast: boolean },
): WorkSummary {
  const steps = parts.filter(isStep);
  const calls = steps.filter((part) => part.type === 'tool-call');
  const statuses = calls.map(stepStatus);
  const count = (...wanted: ToolStatus[]) =>
    statuses.filter((status) => wanted.includes(status)).length;
  // A replayed or snapshot call says awaitingInput; a live pause leaves its message's status.
  const waiting = calls.some(
    (part, i) =>
      part.result === undefined &&
      statuses[i] === 'running' &&
      (part.awaitingInput === true || part.status?.type === 'requires-action'),
  );
  const running = (run.messageRunning && run.isLast) || statuses.includes('running');
  return {
    state: waiting ? 'waiting' : running ? 'running' : 'done',
    steps: steps.length,
    failed: count('error'),
    unknown: count('interrupted'),
    refused: count('refused'),
    notRun: count('notRun', 'canceled'),
    startedAt: steps[0]?.startedAt,
    // Calls made together end in any order; a last step with no end leaves the run without one.
    finishedAt:
      steps.at(-1)?.finishedAt === undefined
        ? undefined
        : Math.max(...steps.map((part) => part.finishedAt ?? 0)),
  };
}
