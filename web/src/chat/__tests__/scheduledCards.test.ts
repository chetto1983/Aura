import { describe, expect, it } from 'vitest';
import { scheduledUnder } from '../scheduledCards';
import type { WorkMessage, WorkPart } from '../toolGrouping';

const task = (taskId: string, name = taskId): WorkPart => ({
  type: 'tool-call',
  toolCallId: `call-${taskId}`,
  toolName: 'task',
  display: {
    type: 'scheduled_task',
    scheduled_task: { taskId, name, kind: 'reminder' },
  } as NonNullable<WorkPart['display']>,
});
const text = (words = 'fatto'): WorkPart => ({ type: 'text', text: words });
const user: WorkMessage = { role: 'user', parts: [text('fallo')] };
const answer = (...parts: WorkPart[]): WorkMessage => ({ role: 'assistant', parts });
const under = (messages: readonly WorkMessage[]) =>
  messages.map((_, i) => scheduledUnder(messages, i).map((card) => card.taskId));

describe('the cards under an answer', () => {
  it('stand under the words that follow the calls, one each', () => {
    expect(under([user, answer(task('a'), task('b')), answer(text())])).toEqual([
      [],
      [],
      ['a', 'b'],
    ]);
  });

  it('stand under a live answer that holds calls and words together', () => {
    expect(under([user, answer(task('a'), text())])).toEqual([[], ['a']]);
  });

  it('do not move under what arrives later, with no question in between', () => {
    expect(under([user, answer(task('a')), answer(text()), answer(text('innaffia'))])).toEqual([
      [],
      [],
      ['a'],
      [],
    ]);
  });

  it('stand at the end of an answer that has no words', () => {
    expect(under([user, answer(task('a')), user, answer(text())])).toEqual([[], ['a'], [], []]);
    expect(under([user, answer(task('a'))])).toEqual([[], ['a']]);
  });

  it('stay with an interrupted answer when a result arrives after it', () => {
    const cut: WorkMessage = {
      ...answer(task('a')),
      status: { type: 'incomplete', reason: 'cancelled' },
    };
    expect(under([user, cut, answer(text('innaffia'))])).toEqual([[], ['a'], []]);
  });

  it('draw a task once when its call is replayed by an approval', () => {
    expect(under([user, answer(task('a')), answer(task('a'), text())])).toEqual([[], [], ['a']]);
  });

  it('draw one card in each answer that scheduled', () => {
    expect(
      under([user, answer(task('a')), answer(text()), user, answer(task('b'), text())]),
    ).toEqual([[], [], ['a'], [], ['b']]);
  });

  it('draw nothing for a payload that is not a task', () => {
    const broken: WorkPart = {
      type: 'tool-call',
      display: { type: 'scheduled_task' },
    };
    expect(under([user, answer(broken, text())])).toEqual([[], []]);
  });
});
