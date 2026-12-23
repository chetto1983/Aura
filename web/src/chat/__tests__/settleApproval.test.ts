import { describe, expect, it } from 'vitest';
import type { ThreadMessageLike } from '@assistant-ui/react';
import type { ResolveAction } from '../../approvals/useApprovals';
import type { ApprovalResolution } from '../../approvals/useThreadApprovals';
import { settleApproval, stopRunning } from '../ExternalStoreChat_folds';
import { asked, call, history, liveRun, round, withheld, type Made } from './workHarness';

const resolution = (action: ResolveAction, id = 'b'): ApprovalResolution => ({
  approval: {
    token: 'park-1',
    conversation_id: 'c-1',
    kind: 'approval',
    question: 'Approve skill_manage (risk=destructive)?',
    priority: 80,
    tool_call_id: id,
  },
  action,
  attemptId: 'attempt-1',
});

interface Marks {
  readonly toolCallId?: string;
  readonly awaitingInput?: boolean;
  readonly refused?: boolean;
  readonly held?: boolean;
}
const marks = (message: ThreadMessageLike | undefined) =>
  ((message?.content ?? []) as readonly Marks[]).map((part) => [
    part.toolCallId,
    part.awaitingInput === true
      ? 'waits'
      : part.refused === true
        ? 'refused'
        : part.held === true
          ? 'held'
          : 'as it was',
  ]);

const ask: Made = { id: 'q', name: 'ask_user', marks: { awaitingInput: true }, result: null };

describe('settleApproval', () => {
  it('marks the declined call refused and leaves the one beside it waiting', () => {
    const messages = history(...round(1, [{ id: 'a' }, asked('b'), asked('c')]));
    expect(marks(settleApproval(messages, resolution('decline')).at(-1))).toEqual([
      ['a', 'as it was'],
      ['b', 'refused'],
      ['c', 'waits'],
    ]);
  });

  it('leaves the list to the resumed run on an accept', () => {
    const messages = history(...round(1, [asked('b')]));
    expect(settleApproval(messages, resolution('accept'))).toBe(messages);
  });

  // Call ids repeat across rounds: the turn that waits is the last one, so it is the one marked.
  it('marks the call of the paused message when an older one has its id', () => {
    const messages = history(...round(1, [{ id: 'b' }]), ...round(3, [asked('b')]));
    const settled = settleApproval(messages, resolution('decline'));
    expect(settled.slice(0, -1)).toEqual(messages.slice(0, -1));
    expect(marks(settled.at(-1))).toEqual([['b', 'refused']]);
  });

  it('a cancel ends every wait, and nothing that waited ran', () => {
    const messages = history(...round(1, [{ id: 'a' }, asked('b'), withheld('w'), ask]));
    const settled = settleApproval(messages, resolution('cancel')).at(-1);
    expect(marks(settled)).toEqual([
      ['a', 'as it was'],
      ['b', 'held'],
      ['w', 'held'],
      ['q', 'held'],
    ]);
    expect(settled?.status).toEqual({ type: 'incomplete', reason: 'tool-calls' });
  });

  // A worker's calls have ids of their own. Its card's cancel ends the whole conversation, though
  // (cancelPauses, internal/runner/runner_resume.go), and with it the calls that waited here.
  it("a worker's card: a decline is the worker's, a cancel ends the thread's waits too", () => {
    const messages = history(...round(1, [asked('b')]));
    const onWorker = (action: ResolveAction): ApprovalResolution => {
      const { approval, ...rest } = resolution(action);
      return { ...rest, approval: { ...approval, source: 'worker-1' } };
    };
    expect(settleApproval(messages, onWorker('decline'))).toBe(messages);
    expect(marks(settleApproval(messages, onWorker('cancel')).at(-1))).toEqual([['b', 'held']]);
  });

  it('changes nothing in a thread that is not paused', () => {
    const messages = history(...round(1, [{ id: 'b' }]));
    expect(settleApproval(messages, resolution('cancel'))).toBe(messages);
    expect(settleApproval([], resolution('cancel'))).toEqual([]);
  });
});

describe('stopRunning', () => {
  it('ends the message that streams, and touches nothing else', () => {
    const run = liveRun();
    const streaming = [...run(...call('a', 'web_search', 1, 2)).messages];
    const stopped = stopRunning(streaming);
    expect(stopped.at(-1)?.status).toEqual({ type: 'incomplete', reason: 'cancelled' });
    expect(stopped.at(-1)?.content).toBe(streaming.at(-1)?.content);
    expect(stopped[0]).toBe(streaming[0]);
    expect(stopRunning(stopped)).toBe(stopped);
    expect(stopRunning([])).toEqual([]);
    const steer: ThreadMessageLike = { id: 's', role: 'user', content: 'and this' };
    expect(stopRunning([...streaming, steer]).map((message) => message.status?.type)).toEqual([
      undefined,
      'incomplete',
      undefined,
    ]);
  });
});
