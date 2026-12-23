import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Approval, ResolveAction, ResolveOutcome } from '../useApprovals';
import { useThreadApprovals } from '../useThreadApprovals';
import { approval } from './approvalCardHarness';

// A conversation answered from more than one place: exactly one of them makes it go on.

const h = vi.hoisted(() => ({ data: [] as Approval[], refetch: vi.fn() }));

vi.mock('../useApprovals', async () => ({
  ...(await vi.importActual<typeof import('../useApprovals')>('../useApprovals')),
  useApprovals: () => ({ data: h.data, refetch: h.refetch }),
}));

const card = (token: string, conversation = 'a') =>
  approval({ token, conversation_id: conversation });
const attempt = (row: Approval, action: ResolveAction = 'accept') => ({
  approval: row,
  action,
  attemptId: `${row.token} ${action}`,
});

function thread() {
  const onResume = vi.fn(() => Promise.resolve());
  const { result } = renderHook(() => useThreadApprovals('a', onResume, vi.fn()));
  const start = (row: Approval, action?: ResolveAction) =>
    result.current.onResolutionStarted(attempt(row, action));
  /** The server's answer, and the list of what still waits after it. */
  const settle = (row: Approval, outcome: ResolveOutcome, left: readonly Approval[] = []) => {
    h.refetch.mockResolvedValueOnce({ data: left });
    return act(() => result.current.onResolved({ ...attempt(row), outcome }));
  };
  return { onResume, start, settle };
}

beforeEach(() => {
  h.data = [];
  h.refetch.mockReset();
});

describe('useThreadApprovals, answers from more than one place', () => {
  it('says which answers the thread goes on from by itself', () => {
    const [first, second] = [card('1'), card('2')];
    h.data = [first, second, card('3', 'b')];
    const { start } = thread();
    expect(start(first)).toBe(true);
    expect(start(card('3', 'b'))).toBe(false);
    expect(start(card('not listed'))).toBe(false);
  });

  it('starts nothing when the server took charge of the run', async () => {
    const only = card('1');
    h.data = [only];
    const { onResume, start, settle } = thread();
    start(only);
    await settle(only, 'continued');
    expect(onResume).not.toHaveBeenCalled();
  });

  // The other card was answered in another tab before this one read the list again: that answer was
  // the last, and its page or the server goes on.
  it('leaves the run to whoever gave the last answer', async () => {
    const [first, second] = [card('1'), card('2')];
    h.data = [first, second];
    const { onResume, start, settle } = thread();
    start(first);
    await settle(first, 'pending');
    expect(onResume).not.toHaveBeenCalled();
  });

  it('goes on once when it gave both, however their replies cross', async () => {
    const [first, second] = [card('1'), card('2')];
    h.data = [first, second];
    const { onResume, start, settle } = thread();
    start(first);
    start(second);
    await settle(first, 'pending');
    await settle(second, 'continue');
    expect(onResume).toHaveBeenCalledTimes(1);
  });
});
