import { describe, expect, it } from 'vitest';
import type { WorkPart } from '../toolGrouping';
import { workSummary } from '../workSummary';

function tool(over: Partial<WorkPart> = {}): WorkPart {
  return { type: 'tool-call', toolCallId: 'c', toolName: 't', result: 'ok', ...over };
}
const settled = { messageRunning: false, isLast: true };
const NONE = { failed: 0, unknown: 0, refused: 0, notRun: 0 };
const complete = { status: { type: 'complete' } };

describe('workSummary', () => {
  it.each([
    ['done', tool(), NONE],
    ['error', tool({ isError: true }), { ...NONE, failed: 1 }],
    ['interrupted', tool({ result: undefined, ...complete }), { ...NONE, unknown: 1 }],
    ['an outcome unknown', tool({ outcomeUnknown: true, isError: true }), { ...NONE, unknown: 1 }],
    ['refused', tool({ refused: true, isError: true }), { ...NONE, refused: 1 }],
    ['notRun', tool({ held: true }), { ...NONE, notRun: 1 }],
    [
      'canceled',
      tool({ display: { type: 'code', code: { cancelled: true } } }),
      { ...NONE, notRun: 1 },
    ],
  ])('%s is counted as itself', (_, part, counts) => {
    expect(workSummary([tool(), part], settled)).toMatchObject({
      state: 'done',
      steps: 2,
      ...counts,
    });
  });

  it('a call in a cancelled or budget-cut turn with no result is not only work done', () => {
    const part = tool({ result: undefined, status: { type: 'incomplete', reason: 'cancelled' } });
    expect(workSummary([part], settled).unknown).toBe(1);
  });

  it('a reasoning step counts when it has text', () => {
    const parts = [{ type: 'reasoning', text: 'a' }, { type: 'reasoning', text: '' }, tool()];
    expect(workSummary(parts, settled).steps).toBe(2);
  });

  it('a call waiting for the person gives waiting, from the history or from the live pause', () => {
    const replayed = tool({ result: undefined, awaitingInput: true, ...complete });
    expect(workSummary([replayed], settled).state).toBe('waiting');
    const live = tool({ result: undefined, status: { type: 'requires-action' } });
    expect(workSummary([live], settled).state).toBe('waiting');
    expect(workSummary([live], settled).unknown).toBe(0);
    // Still waiting while the replay of a call beside it runs.
    expect(workSummary([live, tool()], { ...settled, messageRunning: true }).state).toBe('waiting');
    expect(workSummary([tool({ ...live, refused: true, isError: true })], settled).state).toBe(
      'done',
    );
  });

  it('a running message whose end is in the run is running, even between two steps', () => {
    expect(workSummary([tool(), tool()], { ...settled, messageRunning: true }).state).toBe(
      'running',
    );
    const past = { messageRunning: true, isLast: false };
    expect(workSummary([tool()], past).state).toBe('done');
  });

  it('takes its times from the first and last step, and history has none', () => {
    const timed = [
      tool({ startedAt: 1000, finishedAt: 3000 }),
      tool({ startedAt: 4000, finishedAt: 21000 }),
    ];
    expect(workSummary(timed, settled)).toMatchObject({ startedAt: 1000, finishedAt: 21000 });
    const history = workSummary([tool(), tool()], settled);
    expect(history.startedAt).toBeUndefined();
    expect(history.finishedAt).toBeUndefined();
  });

  it('ends at the latest end when calls made together finish out of order', () => {
    const parts = [
      tool({ startedAt: 1000, finishedAt: 9000 }),
      tool({ startedAt: 1000, finishedAt: 2000 }),
    ];
    expect(workSummary(parts, settled).finishedAt).toBe(9000);
  });

  it('gives no end to a run whose last step has none', () => {
    const parts = [tool({ startedAt: 1000, finishedAt: 3000 }), tool()];
    expect(workSummary(parts, settled).finishedAt).toBeUndefined();
  });
});
