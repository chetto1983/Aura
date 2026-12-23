import { describe, expect, it } from 'vitest';
import type { WorkPart, WorkRun } from '../toolGrouping';
import { workSummary } from '../workSummary';

function tool(over: Partial<WorkPart> = {}): WorkPart {
  return { type: 'tool-call', toolCallId: 'c', toolName: 't', result: 'ok', ...over };
}
const run = (parts: WorkPart[], over: Partial<WorkRun> = {}): WorkRun => ({
  parts,
  keys: parts.map((_, i) => String(i)),
  progress: 'done',
  untimed: false,
  stoppedAfterWork: false,
  ...over,
});
const NONE = { failed: 0, unknown: 0, refused: 0, notRun: 0 };
const NO_TIMES = { startedAt: undefined, finishedAt: undefined };

describe('workSummary', () => {
  it.each([
    ['done', tool(), NONE],
    ['error', tool({ isError: true }), { ...NONE, failed: 1 }],
    [
      'interrupted',
      tool({ result: undefined, status: { type: 'complete' } }),
      { ...NONE, unknown: 1 },
    ],
    ['an outcome unknown', tool({ outcomeUnknown: true, isError: true }), { ...NONE, unknown: 1 }],
    ['refused', tool({ refused: true, isError: true }), { ...NONE, refused: 1 }],
    ['notRun', tool({ held: true }), { ...NONE, notRun: 1 }],
    ['a question answered', tool({ result: undefined, answered: true }), NONE],
    [
      'canceled, which may have acted',
      tool({ display: { type: 'code', code: { cancelled: true } } }),
      { ...NONE, unknown: 1 },
    ],
  ])('%s is counted as itself', (_, part, counts) => {
    expect(workSummary(run([tool(), part]))).toMatchObject({ state: 'done', steps: 2, ...counts });
  });

  it('a call in a stopped or budget-cut turn with no result is not only work done', () => {
    const part = tool({ result: undefined, status: { type: 'incomplete', reason: 'cancelled' } });
    expect(workSummary(run([part])).unknown).toBe(1);
  });

  it('counts the calls, not the reasoning', () => {
    expect(workSummary(run([{ type: 'reasoning', text: 'a' }, tool(), tool()])).steps).toBe(2);
    expect(workSummary(run([{ type: 'reasoning', text: 'a' }])).steps).toBe(0);
  });

  it('is running while a call of it still runs, though the run itself has ended', () => {
    const part = tool({ result: undefined, status: { type: 'running' } });
    expect(workSummary(run([part])).state).toBe('running');
    expect(workSummary(run([part], { progress: 'waiting' })).state).toBe('waiting');
  });

  it('takes its times from the first and last row, and history has none', () => {
    const timed = [
      { type: 'reasoning', text: 'a', startedAt: 1000, finishedAt: 2000 },
      tool({ startedAt: 4000, finishedAt: 21000 }),
    ];
    expect(workSummary(run(timed))).toMatchObject({ startedAt: 1000, finishedAt: 21000 });
    expect(workSummary(run(timed, { untimed: true }))).toMatchObject(NO_TIMES);
    expect(workSummary(run([tool(), tool()]))).toMatchObject(NO_TIMES);
  });

  it('ends at the latest end when calls made together finish out of order', () => {
    const parts = [
      tool({ startedAt: 1000, finishedAt: 9000 }),
      tool({ startedAt: 1000, finishedAt: 2000 }),
    ];
    expect(workSummary(run(parts)).finishedAt).toBe(9000);
  });

  it('gives no end to a run whose last row has none', () => {
    const parts = [tool({ startedAt: 1000, finishedAt: 3000 }), tool()];
    expect(workSummary(run(parts)).finishedAt).toBeUndefined();
  });

  it('keeps the times of the run its calls were watched in, or that it had none to say', () => {
    const worked = { startedAt: 1000, finishedAt: 25000 };
    const call = tool({ startedAt: 2000, finishedAt: 5000, worked });
    const reasoning = { type: 'reasoning', text: 'at last' };
    expect(workSummary(run([call, reasoning]))).toMatchObject(worked);
    expect(workSummary(run([{ ...call, worked: null }, reasoning]))).toMatchObject(NO_TIMES);
  });
});
