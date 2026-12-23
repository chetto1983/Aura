import { describe, expect, it } from 'vitest';
import { isSilentMessage, workRun, type WorkMessage, type WorkPart } from '../toolGrouping';

// Which parts of a thread are one stretch of work: consecutive reasoning and tool calls, running
// ones included, across the messages history draws one per model call.

function tool(id: string, over: Partial<WorkPart> = {}): WorkPart {
  return { type: 'tool-call', toolCallId: id, toolName: 't', argsText: '', result: 'ok', ...over };
}
const think = (text = 'hm'): WorkPart => ({ type: 'reasoning', text });
const say = (text: string): WorkPart => ({ type: 'text', text });
const assistant = (parts: WorkPart[], over: Partial<WorkMessage> = {}): WorkMessage => ({
  role: 'assistant',
  parts,
  status: { type: 'complete' },
  ...over,
});
const user: WorkMessage = { role: 'user', parts: [say('go')] };

const ids = (messages: WorkMessage[], message: number, part: number) =>
  workRun(messages, message, part)?.parts.map((p) => p.toolCallId ?? p.type);

describe('workRun', () => {
  it('reasoning and tools together are one run, told the same from any member', () => {
    const content = [think(), tool('a'), think(), tool('b')];
    const messages = [user, assistant(content)];
    for (const part of [0, 1, 2, 3]) {
      expect(ids(messages, 1, part)).toEqual(['reasoning', 'a', 'reasoning', 'b']);
      expect(workRun(messages, 1, part)?.lead).toEqual({ message: 1, part: 0 });
    }
  });

  it('a single part and the still running tool are members too', () => {
    expect(ids([user, assistant([tool('a')])], 1, 0)).toEqual(['a']);
    const running = assistant([tool('a'), tool('b', { result: undefined })], {
      status: { type: 'running' },
    });
    expect(ids([user, running], 1, 1)).toEqual(['a', 'b']);
  });

  it.each([
    ['answer text', say('here')],
    ['a system notice', tool('x', { display: { type: 'system_event' } })],
    ['a delivered file', tool('x', { display: { type: 'local_artifact' } })],
    ["the workers' report", tool('x', { display: { type: 'swarm_report' } })],
    [
      'a deferred generation',
      tool('x', { toolName: 'video_generate', result: '{"status":"in_progress","job_id":"j"}' }),
    ],
  ])('%s ends the run and is drawn on its own', (_, breaker) => {
    const messages = [user, assistant([tool('a'), breaker, tool('b')])];
    expect(ids(messages, 1, 0)).toEqual(['a']);
    expect(ids(messages, 1, 2)).toEqual(['b']);
    expect(workRun(messages, 1, 1)).toBeNull();
    expect(workRun(messages, 1, 0)?.key).not.toBe(workRun(messages, 1, 2)?.key);
  });

  it('an image being made ends the run; a finished or failed media call is a member', () => {
    const making = assistant(
      [tool('a'), tool('i', { toolName: 'image_generate', result: undefined })],
      {
        status: { type: 'running' },
      },
    );
    expect(workRun([user, making], 1, 1)).toBeNull();
    const failed = assistant([tool('a'), tool('i', { toolName: 'image_generate', result: '{}' })]);
    expect(ids([user, failed], 1, 0)).toEqual(['a', 'i']);
  });

  it('a blank text part does not end a run', () => {
    const messages = [user, assistant([tool('a'), say('  \n'), tool('b')])];
    expect(ids(messages, 1, 0)).toEqual(['a', 'b']);
  });

  it('runs join across the messages of a turn, as history draws one per model call', () => {
    const messages = [
      user,
      assistant([tool('a')]),
      assistant([tool('b')]),
      assistant([think(), say('Done.')]),
    ];
    expect(ids(messages, 2, 0)).toEqual(['a', 'b', 'reasoning']);
    expect(workRun(messages, 3, 0)?.lead).toEqual({ message: 1, part: 0 });
    expect(isSilentMessage(messages, 1)).toBe(false);
    expect(isSilentMessage(messages, 2)).toBe(true);
    expect(isSilentMessage(messages, 3)).toBe(false);
  });

  it.each([
    ['a user message', [user]],
    ['a budget notice', []],
  ])('%s ends the run between two messages', (name, between) => {
    const cut =
      name === 'a budget notice'
        ? { metadata: { custom: { budgetLimit: { reason: 'max_steps' } } } }
        : {};
    const messages = [user, assistant([tool('a')], cut), ...between, assistant([tool('b')])];
    expect(ids(messages, 1, 0)).toEqual(['a']);
  });

  it('the key of a run is its turn and place, the same before and after history redraws it', () => {
    const live = [user, assistant([tool('a'), tool('b'), say('x'), tool('c')])];
    const replay = [
      user,
      assistant([tool('a')]),
      assistant([tool('b')]),
      assistant([say('x')]),
      assistant([tool('c')]),
    ];
    expect(workRun(replay, 1, 0)?.key).toBe(workRun(live, 1, 0)?.key);
    expect(workRun(replay, 4, 0)?.key).toBe(workRun(live, 1, 3)?.key);
    const twice = [...live, user, assistant([tool('a')])];
    expect(workRun(twice, 3, 0)?.key).not.toBe(workRun(twice, 1, 0)?.key);
  });

  it('knows whether it is still the end of the thread, running or left behind', () => {
    const parked = assistant(
      [tool('a', { result: undefined, status: { type: 'requires-action' } })],
      {
        status: { type: 'requires-action', reason: 'interrupt' },
      },
    );
    expect(workRun([user, parked], 1, 0)).toMatchObject({ isLast: true });
    const left = workRun([user, parked, user, assistant([say('ok')])], 1, 0);
    expect(left).toMatchObject({ isLast: false });
    // A call left without a result in a turn the thread has moved past is not still waiting.
    expect(left?.parts[0]?.status).toEqual({ type: 'complete' });
  });

  it('is null for no part, a text part and a user message', () => {
    expect(workRun([user], 0, 0)).toBeNull();
    expect(workRun([user, assistant([say('x')])], 1, 0)).toBeNull();
    expect(workRun([], 3, 1)).toBeNull();
  });
});

// A resumed run replays its parked call in a message of its own, and the tab keeps the parked one.
describe('a replayed parked call', () => {
  const paused = { status: { type: 'requires-action', reason: 'interrupt' } };
  const waiting = (id: string, over: Partial<WorkPart> = {}) =>
    tool(id, { result: undefined, status: { type: 'requires-action' }, ...over });
  const parts = (messages: WorkMessage[]) => workRun(messages, messages.length - 1, 0)?.parts;
  const calls = (messages: WorkMessage[]) =>
    parts(messages)?.map((part) => [part.toolCallId, part.result ?? 'waiting']);

  it('is one step, the replay, and the hidden part keeps the others in place', () => {
    const messages = [user, assistant([waiting('b'), tool('c')], paused), assistant([tool('b')])];
    expect(calls(messages)).toEqual([
      ['c', 'ok'],
      ['b', 'ok'],
    ]);
    expect(workRun(messages, 1, 0)).toBeNull();
    expect(workRun(messages, 1, 1)?.lead).toEqual({ message: 1, part: 1 });
  });

  it('parked twice leaves only the last replay', () => {
    const messages = [
      user,
      assistant([waiting('b', { toolName: 'send', argsText: '{"to":"a"}' })], paused),
      assistant([waiting('b', { toolName: '', argsText: '' })], paused),
      assistant([tool('b', { toolName: '', argsText: '' })]),
    ];
    expect(calls(messages)).toEqual([['b', 'ok']]);
    expect(parts(messages)?.[0]).toMatchObject({ toolName: 'send', argsText: '{"to":"a"}' });
    expect(isSilentMessage(messages, 1)).toBe(true);
    expect(isSilentMessage(messages, 2)).toBe(true);
  });

  it('that nothing repeats stays and waits', () => {
    const messages = [user, assistant([tool('a'), waiting('b')], paused)];
    expect(parts(messages)?.map((part) => part.status?.type)).toEqual([
      undefined,
      'requires-action',
    ]);
  });

  it('never leaves out a call with a result, nor one of an earlier turn', () => {
    const settled = [user, assistant([tool('b')]), assistant([tool('b', { result: 'again' })])];
    expect(calls(settled)).toEqual([
      ['b', 'ok'],
      ['b', 'again'],
    ]);
    const turns = [user, assistant([waiting('b')], paused), user, assistant([tool('b')])];
    expect(workRun(turns, 1, 0)?.parts).toHaveLength(1);
  });

  it('beside a parallel call still waiting keeps both, one of them waiting', () => {
    const messages = [
      user,
      assistant([waiting('a'), waiting('b')], paused),
      assistant([tool('a')]),
    ];
    expect(calls(messages)).toEqual([
      ['b', 'waiting'],
      ['a', 'ok'],
    ]);
  });
});
