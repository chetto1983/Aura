import { describe, expect, it } from 'vitest';
import {
  isSilentMessage,
  workSlots,
  workStep,
  type WorkMessage,
  type WorkPart,
} from '../toolGrouping';

// Which parts of a thread are one stretch of work: consecutive reasoning and tool calls, running
// ones included, across the messages history draws one per model call. What a pause, an answer and
// the refresh do to them is tested on real frames in WorkLine.history.test.tsx.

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
  workStep(messages, message, part)?.run.parts.map((p) => p.toolCallId ?? p.type);
const keyOf = (messages: WorkMessage[], message: number, part: number) =>
  workStep(messages, message, part)?.key;
/** What each message draws: where a run begins, and the parts on their own. */
const drawn = (messages: WorkMessage[]) =>
  messages.map((_, m) =>
    workSlots(messages, m).map(({ index, run }) => `${run ? 'run' : 'part'} ${String(index)}`),
  );

describe('workStep', () => {
  it('reasoning and tools together are one run, told the same from any member', () => {
    const messages = [user, assistant([think(), tool('a'), think(), tool('b')])];
    for (const part of [0, 1, 2, 3]) {
      expect(ids(messages, 1, part)).toEqual(['reasoning', 'a', 'reasoning', 'b']);
    }
    expect(drawn(messages)).toEqual([[], ['run 0']]);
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
    [
      'a deferred generation',
      tool('x', { toolName: 'video_generate', result: '{"status":"in_progress","job_id":"j"}' }),
    ],
  ])('%s ends the run and is drawn on its own', (_, breaker) => {
    const messages = [user, assistant([tool('a'), breaker, tool('b')])];
    expect(ids(messages, 1, 0)).toEqual(['a']);
    expect(ids(messages, 1, 2)).toEqual(['b']);
    expect(workStep(messages, 1, 1)).toBeNull();
    expect(drawn(messages)).toEqual([[], ['run 0', 'part 1', 'run 2']]);
  });

  const spawn = (over: Partial<WorkPart> = {}) => tool('s', { toolName: 'swarm_spawn', ...over });

  it.each<[string, Partial<WorkPart>]>([
    ['swarm_spawn call answered', {}],
    ['swarm_spawn call running', { result: undefined }],
    ['swarm_spawn call refused', { isError: true }],
    ['swarm_control call answered', { toolName: 'swarm_control' }],
    ['swarm_control call refused', { toolName: 'swarm_control', isError: true }],
  ])('a %s is not drawn: no row, no line, no break', (_, over) => {
    const status = { type: over.result === undefined && 'result' in over ? 'running' : 'complete' };
    const alone = [user, assistant([spawn(over)], { status })];
    expect(drawn(alone)).toEqual([[], []]);
    expect(isSilentMessage(alone, 1)).toBe(true);
    expect(workStep(alone, 1, 0)).toBeNull();

    const between_ = [user, assistant([tool('a'), spawn(over), tool('b')], { status })];
    expect(ids(between_, 1, 0)).toEqual(['a', 'b']);
  });

  it('an image being made ends the run; a finished or failed media call is a member', () => {
    const making = assistant(
      [tool('a'), tool('i', { toolName: 'image_generate', result: undefined })],
      { status: { type: 'running' } },
    );
    expect(workStep([user, making], 1, 1)).toBeNull();
    const failed = assistant([tool('a'), tool('i', { toolName: 'image_generate', result: '{}' })]);
    expect(ids([user, failed], 1, 0)).toEqual(['a', 'i']);
  });

  it('a call that outlasts what is drawn beside it keeps its own run going', () => {
    const making = assistant(
      [
        tool('a', { result: undefined, status: { type: 'running' } }),
        tool('i', { toolName: 'image_generate', result: undefined }),
      ],
      { status: { type: 'running' } },
    );
    expect(workStep([user, making], 1, 0)?.run.progress).toBe('done');
    expect(workStep([user, making], 1, 0)?.part.status).toEqual({ type: 'running' });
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
    expect(drawn(messages)).toEqual([[], ['run 0'], [], ['part 1']]);
    expect([1, 2, 3].map((m) => isSilentMessage(messages, m))).toEqual([false, true, false]);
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

  it('a step has the same key before and after history redraws it, and no other has it', () => {
    const live = [user, assistant([think(), say('x'), tool('a'), think(), tool('b'), think()])];
    const replay = [
      user,
      assistant([tool('a'), say('x')]),
      assistant([tool('b')]),
      assistant([think()]),
    ];
    expect(keyOf(replay, 1, 0)).toBe(keyOf(live, 1, 2));
    expect(keyOf(replay, 2, 0)).toBe(keyOf(live, 1, 4));
    expect(keyOf(replay, 3, 0)).toBe(keyOf(live, 1, 5));
    const twice = [user, assistant([tool('a'), tool('a'), think()]), user, assistant([tool('a')])];
    const keys = [keyOf(twice, 1, 0), keyOf(twice, 1, 1), keyOf(twice, 1, 2), keyOf(twice, 3, 0)];
    expect(new Set(keys).size).toBe(4);
  });

  it('is null for no part, a text part and a user message', () => {
    expect(workStep([user], 0, 0)).toBeNull();
    expect(workStep([user, assistant([say('x')])], 1, 0)).toBeNull();
    expect(workStep([], 3, 1)).toBeNull();
    expect(workSlots([], 3)).toEqual([]);
  });
});
