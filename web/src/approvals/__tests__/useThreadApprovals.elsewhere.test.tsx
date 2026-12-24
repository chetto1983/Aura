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
  const onFocus = vi.fn();
  const { result, rerender } = renderHook(() => useThreadApprovals('a', onResume, onFocus));
  /** The list as a poll reads it. */
  const list = (rows: readonly Approval[]) => {
    h.data = [...rows];
    rerender();
  };
  const start = (row: Approval, action?: ResolveAction) =>
    result.current.onResolutionStarted(attempt(row, action));
  /** The server's answer, and the list of what still waits after it. */
  const settle = (row: Approval, outcome: ResolveOutcome, left: readonly Approval[] = []) => {
    h.refetch.mockResolvedValueOnce({ data: left });
    return act(() => result.current.onResolved({ ...attempt(row), outcome }));
  };
  const settleUnread = (row: Approval, outcome: ResolveOutcome) => {
    h.refetch.mockRejectedValueOnce(new Error('offline'));
    return act(() => result.current.onResolved({ ...attempt(row), outcome }));
  };
  const fail = (row: Approval, action: ResolveAction) =>
    act(() => result.current.onResolutionFailed(attempt(row, action)));
  return { onResume, onFocus, list, start, settle, settleUnread, fail };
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

  // A card the server still counts is not in this list: another tab has answered it since, or it is
  // a draft, which the list leaves out. The answer to that one goes on.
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

  it('starts nothing either when that list could not be read', async () => {
    const only = card('1');
    h.data = [only];
    const { onResume, list, start, settleUnread } = thread();
    start(only);
    await settleUnread(only, 'pending');
    list([]);
    expect(onResume).not.toHaveBeenCalled();
  });

  it('goes on from the last of its own answers after such a list', async () => {
    const [first, second] = [card('1'), card('2')];
    h.data = [first, second];
    const { onResume, list, start, settle, settleUnread } = thread();
    start(first);
    start(second);
    await settleUnread(first, 'pending');
    list([]);
    await settle(second, 'continue');
    expect(onResume).toHaveBeenCalledTimes(1);
  });
});

// The server does not count a background worker's question, and the list still shows it.
describe("useThreadApprovals, beside a worker's question", () => {
  const [mail, question] = [card('mail'), card('worker')];

  it('goes on from its own last answer, and moves to the question', async () => {
    h.data = [mail, question];
    const { onResume, onFocus, list, start, settle } = thread();
    start(mail);
    await settle(mail, 'continue', [question]);
    list([question]);
    expect(onResume).toHaveBeenCalledTimes(1);
    expect(onFocus).toHaveBeenLastCalledWith(question);

    expect(start(question)).toBe(true);
    await settle(question, 'approved');
    expect(onResume).toHaveBeenCalledTimes(1);
  });

  it('goes on again from a later approval, with the question still there', async () => {
    h.data = [mail, question];
    const { onResume, list, start, settle } = thread();
    start(mail);
    await settle(mail, 'continue', [question]);
    const later = card('later');
    list([later, question]);
    start(later);
    await settle(later, 'continue', [question]);
    expect(onResume).toHaveBeenCalledTimes(2);
  });

  it('starts nothing when the question is answered first', async () => {
    h.data = [question, mail];
    const { onResume, start, settle } = thread();
    start(question);
    await settle(question, 'pending', [mail]);
    expect(onResume).not.toHaveBeenCalled();
    start(mail);
    await settle(mail, 'continue');
    expect(onResume).toHaveBeenCalledTimes(1);
  });

  it('goes on when the list cannot be read, or still holds the answered card', async () => {
    h.data = [mail, question];
    const unread = thread();
    unread.start(mail);
    await unread.settleUnread(mail, 'continue');
    unread.list([question]);
    expect(unread.onResume).toHaveBeenCalledTimes(1);

    h.data = [mail, question];
    const stale = thread();
    stale.start(mail);
    await stale.settle(mail, 'continue', [mail, question]);
    stale.list([question]);
    expect(stale.onResume).toHaveBeenCalledTimes(1);
  });

  it('goes on when the question arrives while the answer is on its way', async () => {
    h.data = [mail];
    const { onResume, list, start, settle } = thread();
    start(mail);
    h.refetch.mockImplementationOnce(() => {
      list([question]);
      return Promise.resolve({ data: [question] });
    });
    await settle(mail, 'continue', [question]);
    expect(onResume).toHaveBeenCalledTimes(1);
  });

  it('waits for a cancel on its way, and goes on when that fails', async () => {
    h.data = [mail, question];
    const { onResume, start, settle, fail } = thread();
    start(mail);
    start(question, 'cancel');
    await settle(mail, 'continue', [question]);
    expect(onResume).not.toHaveBeenCalled();
    await fail(question, 'cancel');
    expect(onResume).toHaveBeenCalledTimes(1);
  });
});
