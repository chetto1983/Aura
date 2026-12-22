import { describe, expect, it } from 'vitest';
import { act, renderHook } from '@testing-library/react';
import {
  approvalGroup,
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
const decided = (token: string, state: 'approved' | 'declined' = 'declined'): GroupEvent => ({
  type: 'decided',
  token,
  state,
});
const toggled = (token: string): GroupEvent => ({ type: 'toggled', token });
const after = (...events: readonly GroupEvent[]) => events.reduce(approvalGroup, NO_GROUP);
const lines = (group: ApprovalGroup) =>
  group.lines.map(({ approval, state }) => `${approval.token} ${state}`);

describe('approvalGroup', () => {
  it('lists in the order of the calls', () => {
    const group = after(listed([b, a, c]));
    expect(lines(group)).toEqual(['a waiting', 'b waiting', 'c waiting']);
    expect(group).toMatchObject({ open: 'a', lead: 'a' });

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
    expect(group).toMatchObject({ open: 'b', lead: 'b', opened: before.opened + 1 });
    expect(lines(approvalGroup(group, decided('b', 'approved')))[1]).toBe('b approved');
  });

  it('a decision that lands while another line was opened by hand leaves that one open', () => {
    const before = after(listed([a, b, c]), toggled('c'));
    const group = approvalGroup(before, decided('a'));
    expect(lines(group)[0]).toBe('a declined');
    expect(group).toMatchObject({ open: 'c', lead: 'a', opened: before.opened });
  });

  it('a decision on a line it does not hold, or already decided, changes nothing', () => {
    const group = after(listed([a, b]), decided('a'));
    expect(approvalGroup(group, decided('z'))).toBe(group);
    expect(approvalGroup(group, decided('a', 'approved'))).toBe(group);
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
    expect(group).toMatchObject({ open: 'a', lead: 'a', opened: before.opened });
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
    expect(group).toMatchObject({ open: 'b', lead: 'b', opened: before.opened, id: before.id });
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
      expect(group).toMatchObject({ lines: [], open: undefined, lead: undefined });
    }
  });

  it('the last decision stays drawn, and decided, while the server still lists it', () => {
    const last = after(listed([a]), decided('a', 'approved'));
    expect(last.open).toBe('a');
    expect(approvalGroup(last, listed([a]))).toBe(last);
    // With the stale row still there, the one that arrives opens like any other.
    const group = approvalGroup(last, listed([a, b]));
    expect(lines(group)).toEqual(['a approved', 'b waiting']);
    expect(group).toMatchObject({ open: 'b', lead: 'b', opened: last.opened + 1 });
  });

  it('the next approval starts a new one', () => {
    const first = after(listed([a]), decided('a'));
    for (const last of [first, approvalGroup(first, listed([]))]) {
      const group = approvalGroup(last, listed([b]));
      expect(lines(group)).toEqual(['b waiting']);
      expect(group).toMatchObject({ open: 'b', lead: 'b', opened: first.opened + 1 });
      expect(group.id).toBe(first.id + 1);
    }
  });

  it('another conversation starts a new one: no line of the old thread stays', () => {
    const first = after(listed([a, b]), decided('a'));
    const group = approvalGroup(first, listed([row('z', 'c1', { conversation_id: 'other' })]));
    expect(lines(group)).toEqual(['z waiting']);
    expect(group).toMatchObject({ open: 'z', lead: 'z', opened: first.opened + 1 });
    expect(group.id).toBe(first.id + 1);
  });

  it('toggling opens another line, or closes the open one, without a new lead', () => {
    const before = after(listed([a, b]));
    const other = approvalGroup(before, toggled('b'));
    expect(other).toMatchObject({ open: 'b', lead: 'a', opened: before.opened });
    const closed = approvalGroup(other, toggled('b'));
    expect(closed).toMatchObject({ open: undefined, lead: 'a', opened: before.opened });
  });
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
      result.current.decided('a', 'approved');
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
