import { describe, expect, it } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import {
  approvalGroup,
  lineOutcome,
  NO_GROUP,
  useApprovalGroup,
  type ApprovalGroup,
  type GroupEvent,
} from '../approvalGroup';
import type { Approval } from '../useApprovals';

const CALLS = ['c1', 'c2', 'c3'];

const row = (token: string, call?: string, over: Partial<Approval> = {}): Approval => ({
  token,
  conversation_id: 'conv',
  kind: 'approval',
  question: `Approve ${token}?`,
  priority: 80,
  ...(call !== undefined ? { tool_call_id: call } : {}),
  ...over,
});
const a = row('a', 'c1');
const b = row('b', 'c2');
const c = row('c', 'c3');

const listed = (
  approvals: readonly Approval[],
  callIds: readonly string[] = CALLS,
): GroupEvent => ({ type: 'listed', approvals, callIds });
/** An answer to a card: begun is a worker's, and held says that another card of the turn waits. */
const decided = (
  token: string,
  state: 'approved' | 'begun' | 'declined' = 'declined',
  held = false,
): GroupEvent => ({
  type: 'decided',
  resolution: {
    approval: [a, b, c].find((known) => known.token === token) ?? row(token),
    action: state === 'declined' ? 'decline' : 'accept',
    outcome: state === 'begun' ? 'approved' : held ? 'pending' : 'continue',
  },
});
const toggled = (token: string): GroupEvent => ({ type: 'toggled', token });
const after = (...events: readonly GroupEvent[]) => events.reduce(approvalGroup, NO_GROUP);
const lines = (group: ApprovalGroup) =>
  group.lines.map(({ approval, state }) => `${approval.token} ${state}`);

describe('approvalGroup', () => {
  it('lists in the order of the calls', () => {
    const group = after(listed([b, a, c]));
    expect(lines(group)).toEqual(['a waiting', 'b waiting', 'c waiting']);
    expect(group).toMatchObject({ open: 'a' });

    const unknown = [row('x'), row('y', 'elsewhere')];
    expect(lines(after(listed([...unknown, b, a])))).toEqual([
      'a waiting',
      'b waiting',
      'x waiting',
      'y waiting',
    ]);
  });

  // Call ids repeat across rounds: the one that waits is the latest.
  it('places a repeated call id by its last call', () => {
    expect(lines(after(listed([a, b], ['c1', 'c2', 'c1'])))).toEqual(['b waiting', 'a waiting']);
  });

  it('takes only approvals that wait', () => {
    const others = [
      row('q', 'c1', { kind: 'clarification' }),
      row('old', 'c2', { terminal: true }),
    ];
    expect(after(listed(others))).toBe(NO_GROUP);
    expect(lines(after(listed([...others, c])))).toEqual(['c waiting']);
  });

  it('a decision marks its line and opens the first one waiting', () => {
    const before = after(listed([b, a, c]));
    const group = approvalGroup(before, decided('a'));
    expect(lines(group)).toEqual(['a declined', 'b waiting', 'c waiting']);
    expect(group).toMatchObject({ open: 'b', opened: before.opened + 1 });
    expect(lines(approvalGroup(group, decided('b', 'approved')))[1]).toBe('b approved');
  });

  it('a decision that lands while another line was opened by hand leaves that one open', () => {
    const before = after(listed([a, b, c]), toggled('c'));
    const group = approvalGroup(before, decided('a'));
    expect(lines(group)[0]).toBe('a declined');
    expect(group).toMatchObject({ open: 'c', opened: before.opened });
  });

  it('a decision on a line it does not hold, or already decided, changes nothing', () => {
    const group = after(listed([a, b]), decided('a'));
    expect(approvalGroup(group, decided('z'))).toBe(group);
    expect(approvalGroup(group, decided('a', 'approved'))).toBe(group);
  });

  it('a line decided outside the card closes, and opens no other', () => {
    const before = after(listed([a, b]));
    const group = approvalGroup(before, {
      type: 'decided',
      resolution: { approval: a, action: 'accept', outcome: 'continue' },
      outside: true,
    });
    expect(lines(group)).toEqual(['a approved', 'b waiting']);
    expect(group).toMatchObject({ open: 'a', opened: before.opened, shown: before.shown });
  });

  it('keeps a decided line when the server drops it', () => {
    const group = after(listed([a, b, c]), decided('a'), listed([c, b]));
    expect(lines(group)).toEqual(['a declined', 'b waiting', 'c waiting']);
    expect(group.open).toBe('b');
  });

  it.each([
    ['drops it', [c, b]],
    ['marks it terminal', [c, b, row('a', 'c1', { terminal: true })]],
  ])('a line closed elsewhere stays, and nothing opens by itself: the server %s', (_, rows) => {
    const before = after(listed([a, b, c]));
    const group = approvalGroup(before, listed(rows));
    expect(lines(group)).toEqual(['a gone', 'b waiting', 'c waiting']);
    expect(group).toMatchObject({ open: 'a', opened: before.opened });
  });

  it('an answer that lands after a poll dropped its row wins, and opens the next line', () => {
    const group = after(listed([a, b]), listed([b]), decided('a', 'approved'));
    expect(lines(group)).toEqual(['a approved', 'b waiting']);
    expect(group.open).toBe('b');
  });

  it('a line the server lists again waits again', () => {
    expect(lines(after(listed([a, b]), listed([b]), listed([a, b])))).toEqual([
      'a waiting',
      'b waiting',
    ]);
  });

  it('an approval that arrives later joins at its place and does not steal the open line', () => {
    const before = after(listed([b]));
    const group = approvalGroup(before, listed([b, a]));
    expect(lines(group)).toEqual(['a waiting', 'b waiting']);
    expect(group).toMatchObject({ open: 'b', opened: before.opened, id: before.id });
  });

  it('calls known later reorder the lines and open nothing', () => {
    const before = after(listed([b, a], []));
    expect(lines(before)).toEqual(['b waiting', 'a waiting']);
    const group = approvalGroup(before, listed([b, a]));
    expect(lines(group)).toEqual(['a waiting', 'b waiting']);
    expect(group).toMatchObject({ open: 'b', opened: before.opened });
  });

  it('a list that says nothing new, in any order, is the same group', () => {
    const group = after(listed([a, b, c]), decided('a'));
    expect(approvalGroup(group, listed([c, b]))).toBe(group);
    expect(approvalGroup(group, listed([b, c], [...CALLS, 'c4']))).toBe(group);
    expect(approvalGroup(NO_GROUP, listed([]))).toBe(NO_GROUP);
  });

  it('the group empties when nothing waits', () => {
    for (const group of [
      after(listed([a, b]), decided('a'), decided('b'), listed([])),
      after(listed([a, b, c]), listed([])),
      after(listed([a, b]), decided('a'), listed([])),
    ]) {
      expect(group).toMatchObject({ lines: [], open: undefined });
    }
  });

  it('the last decision stays drawn, and decided, while the server still lists it', () => {
    const last = after(listed([a]), decided('a', 'approved'));
    expect(last.open).toBe('a');
    expect(approvalGroup(last, listed([a]))).toBe(last);
    // With the stale row still there, the one that arrives opens like any other.
    const group = approvalGroup(last, listed([a, b]));
    expect(lines(group)).toEqual(['a approved', 'b waiting']);
    expect(group).toMatchObject({ open: 'b', opened: last.opened + 1 });
  });

  it('the next approval starts a new one', () => {
    const first = after(listed([a]), decided('a'));
    for (const last of [first, approvalGroup(first, listed([]))]) {
      const group = approvalGroup(last, listed([b]));
      expect(lines(group)).toEqual(['b waiting']);
      expect(group).toMatchObject({ open: 'b', opened: first.opened + 1 });
      expect(group.id).toBe(first.id + 1);
    }
  });

  it('another conversation starts a new one: no line of the old thread stays', () => {
    const first = after(listed([a, b]), decided('a'));
    const group = approvalGroup(first, listed([row('z', 'c1', { conversation_id: 'other' })]));
    expect(lines(group)).toEqual(['z waiting']);
    expect(group).toMatchObject({ open: 'z', opened: first.opened + 1 });
    expect(group.id).toBe(first.id + 1);
  });

  it('toggling opens another line, or closes the open one, without a new lead', () => {
    const before = after(listed([a, b]));
    const other = approvalGroup(before, toggled('b'));
    expect(other).toMatchObject({ open: 'b', opened: before.opened });
    const closed = approvalGroup(other, toggled('b'));
    expect(closed).toMatchObject({ open: undefined, opened: before.opened });
  });

  // `shown` pauses the answers; `opened` also scrolls and moves the focus.
  it('counts every opening, by hand too, and no closing', () => {
    const before = after(listed([a, b, c]));
    expect(before.shown).toBe(1);
    const byHand = approvalGroup(before, toggled('b'));
    expect(byHand).toMatchObject({ shown: 2, opened: 1 });
    const closed = approvalGroup(byHand, toggled('b'));
    expect(closed).toMatchObject({ shown: 2, opened: 1 });
    expect(approvalGroup(closed, toggled('b'))).toMatchObject({ shown: 3, opened: 1 });
    expect(approvalGroup(before, decided('a'))).toMatchObject({ shown: 2, opened: 2 });
  });

  it('a cancel closes every line that waited, and the next approval starts a new group', () => {
    const before = after(listed([a, b, c]), decided('a', 'approved'));
    const group = approvalGroup(before, { type: 'cancelled', token: 'b' });
    expect(lines(group)).toEqual(['a approved', 'b cancelled', 'c cancelled']);
    expect(group).toMatchObject({ open: 'b', opened: before.opened });
    // The calls can change while the old list is still there: nothing waits again.
    expect(approvalGroup(group, listed([b, c], [...CALLS, 'c4']))).toMatchObject({
      lines: [{ state: 'cancelled' }, { state: 'cancelled' }],
      opened: before.opened,
    });
    const next = approvalGroup(group, listed([row('d')]));
    expect(lines(next)).toEqual(['d waiting']);
    // A reply that comes late, after a thread switch included, closes nothing of another group.
    expect(approvalGroup(next, { type: 'cancelled', token: 'b' })).toBe(next);
    expect(next).toMatchObject({ open: 'd', id: group.id + 1 });
  });

  it('holds what was approved until an answer lets the turn go on', () => {
    const first = after(listed([a, b, c]), decided('a', 'approved', true));
    const second = approvalGroup(first, decided('b', 'declined', true));
    expect(lines(second)).toEqual(['a held', 'b declined', 'c waiting']);
    expect(lines(approvalGroup(second, decided('c')))[0]).toBe('a approved');
    // The server goes on by itself: no run starts here to say so.
    const continued: GroupEvent = {
      type: 'decided',
      resolution: { approval: c, action: 'decline', outcome: 'continued' },
    };
    expect(lines(approvalGroup(second, continued))[0]).toBe('a begun');
  });

  it.each(['approved', 'rejected', 'pending'] as const)(
    'an answer to a worker lets go of nothing, whatever the server says: %s',
    (outcome) => {
      const worker = row('w', undefined, { source: 'worker-1' });
      const action = outcome === 'rejected' ? 'decline' : 'accept';
      const group = after(listed([a, b, worker]), decided('a', 'approved', true), {
        type: 'decided',
        resolution: { approval: worker, action, outcome },
      });
      const own = action === 'accept' ? 'w begun' : 'w declined';
      expect(lines(group)).toEqual(['a held', 'b waiting', own]);
    },
  );

  // Answered on another device, or expired: this page cannot tell whether the held one left.
  describe('one that was held, by what the list still has', () => {
    const worker = row('w', undefined, { source: 'worker-1' });
    const held = after(listed([a, b, worker]), decided('a', 'approved', true));

    it.each([
      ['a card of a worker', [worker], 'unsettled'],
      ['its own row, not let go of yet', [a, worker], 'unsettled'],
      ['an expired card', [{ ...b, terminal: true }, worker], 'unsettled'],
      ['a question of its turn', [row('q', undefined, { kind: 'clarification' }), worker], 'held'],
    ])('%s', (_name, rows, state) => {
      const group = approvalGroup(held, listed(rows));
      expect(lines(group)).toEqual([`a ${state}`, 'b gone', 'w waiting']);
      // The turn can park again: what it did meanwhile stays unknown.
      expect(lines(approvalGroup(group, listed([c, worker])))[0]).toBe(`a ${state}`);
    });
  });

  it('a cancel takes back what was approved and held, never a decline', () => {
    const held = after(
      listed([a, b, c]),
      decided('a', 'approved', true),
      decided('b', 'declined', true),
    );
    expect(lines(approvalGroup(held, { type: 'cancelled', token: 'c' }))).toEqual([
      'a cancelled',
      'b declined',
      'c cancelled',
    ]);
  });

  it('Stop takes back only what was approved and held, in its own conversation', () => {
    const held = after(listed([a, b, c]), decided('a', 'approved', true));
    const stop = (group: ApprovalGroup, conversationId = 'conv', taken = true) =>
      approvalGroup(group, { type: 'stopped', conversationId, taken });
    const over = stop(held);
    expect(lines(over)).toEqual(['a cancelled', 'b waiting', 'c waiting']);
    expect(over.open).toBe('b');
    expect(stop(held, 'x')).toBe(held);
    expect(stop(held, 'conv', false)).toBe(held);
    const pressed = approvalGroup(held, {
      type: 'stopping',
      conversationId: 'conv',
      running: false,
    });
    expect(stop(pressed, 'x')).toBe(pressed);
  });

  describe('what Stop makes of an approved line', () => {
    const stopping = (running = false): GroupEvent => ({
      type: 'stopping',
      conversationId: 'conv',
      running,
    });
    const over = (taken: boolean): GroupEvent => ({
      type: 'stopped',
      conversationId: 'conv',
      taken,
    });
    const said = (group: ApprovalGroup) => group.lines.map((line) => lineOutcome(group, line));
    const BEGUN: GroupEvent = { type: 'begun' };

    it.each(['approved', 'declined'] as const)(
      'one held until the last was %s has not begun: cancelled',
      (last) => {
        const group = after(
          listed([a, b, c]),
          decided('a', 'approved', true),
          stopping(),
          decided('b', last),
        );
        expect(said(group)).toEqual([
          'stopping',
          last === 'approved' ? 'stopping' : last,
          undefined,
        ]);
        expect(lines(approvalGroup(group, over(true)))[0]).toBe('a cancelled');
        // Refused, and nobody knows: a later Stop does not make it cancelled.
        const refused = approvalGroup(group, over(false));
        expect(lines(refused)[0]).toBe('a unsettled');
        expect(lines([stopping(), over(true)].reduce(approvalGroup, refused))[0]).toBe(
          'a unsettled',
        );
      },
    );

    it('one given to a run that is on: unknown', () => {
      const group = after(listed([a, b]), decided('a', 'approved'), BEGUN, stopping(true));
      expect(said(group)).toEqual(['stopping', undefined]);
      expect(lines(approvalGroup(group, over(true)))).toEqual(['a unsettled', 'b waiting']);
    });

    it('one that an earlier run took is not held with a later one', () => {
      const group = after(
        listed([a, b, c]),
        decided('a', 'approved'),
        BEGUN,
        decided('b', 'approved', true),
      );
      expect(said(group)).toEqual(['answered', 'held', undefined]);
      const next = [stopping(), over(true)].reduce(approvalGroup, group);
      expect(lines(next)).toEqual(['a begun', 'b cancelled', 'c waiting']);
    });

    it('one that a worker has: unknown, not cancelled', () => {
      const group = after(listed([a, b]), stopping(), decided('a', 'begun'), over(true));
      expect(lines(group)).toEqual(['a unsettled', 'b waiting']);
    });
  });
});

// The texts corrected in a message are what its line shows once it is sent, whatever the server
// still lists.
it('a decided line keeps the approval it was answered with', () => {
  const corrected = { ...a, question: 'Corrected' };
  const group = after(listed([a, b]), {
    type: 'decided',
    resolution: { approval: corrected, action: 'accept', outcome: 'continue' },
  });
  expect(group.lines[0]).toEqual({ approval: corrected, state: 'approved' });
  const listedStill = approvalGroup(group, listed([a, b]));
  expect(listedStill.lines[0]?.approval).toBe(corrected);
  expect(approvalGroup(listedStill, listed([b])).lines[0]?.approval).toBe(corrected);
});

describe('useApprovalGroup', () => {
  it('follows the rows and the calls in the same render, and its own events', () => {
    const { result, rerender } = renderHook(
      ({ rows, calls }: { rows: readonly Approval[]; calls: readonly string[] }) =>
        useApprovalGroup(rows, calls),
      { initialProps: { rows: [b, a], calls: CALLS } },
    );
    const now = () => lines(result.current.group);
    expect(now()).toEqual(['a waiting', 'b waiting']);
    act(() => {
      result.current.decided({ approval: a, action: 'accept', outcome: 'continue' });
    });
    expect(now()).toEqual(['a approved', 'b waiting']);
    act(() => {
      result.current.toggle('a');
    });
    expect(result.current.group.open).toBe('a');

    rerender({ rows: [row('z', 'c1', { conversation_id: 'other' })], calls: CALLS });
    expect(now()).toEqual(['z waiting']);

    // Ids read again from a changed message list, equal in content, start no loop.
    rerender({ rows: [], calls: [...CALLS] });
    expect(now()).toEqual([]);
  });
});
