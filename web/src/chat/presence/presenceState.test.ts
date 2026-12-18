import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  BEAT_MS,
  derivePresenceState,
  useRunBeat,
  type PresenceSignals,
  type PresenceState,
} from './presenceState';

const QUIET: PresenceSignals = {
  running: false,
  approvalPending: false,
  questionPending: false,
  workerRunning: false,
  workerAsking: false,
  workerQueued: false,
  beat: null,
};

describe('derivePresenceState', () => {
  it.each<[string, Partial<PresenceSignals>, PresenceState]>([
    ['nothing at all', {}, 'idle'],
    ['a run', { running: true }, 'working'],
    ['a worker running with the chat idle', { workerRunning: true }, 'working'],
    ['a question', { running: true, questionPending: true }, 'needs-input'],
    ['a worker asking with the chat idle', { workerAsking: true }, 'needs-input'],
    [
      'an approval over a question',
      { approvalPending: true, questionPending: true },
      'awaiting-approval',
    ],
    ['an approval mid-run', { running: true, approvalPending: true }, 'awaiting-approval'],
    ['a worker queued with nothing else on', { workerQueued: true }, 'queued'],
    ['work over a queued worker', { running: true, workerQueued: true }, 'working'],
    ['the success beat', { beat: 'success' }, 'success'],
    [
      'the success beat over a worker still running',
      { beat: 'success', workerRunning: true },
      'success',
    ],
    [
      'a parked approval over the success beat',
      { beat: 'success', approvalPending: true },
      'awaiting-approval',
    ],
    ['a question over the success beat', { beat: 'success', questionPending: true }, 'needs-input'],
    ['the error beat over an approval', { beat: 'error', approvalPending: true }, 'error'],
  ])('shows %s', (_, signals, state) => {
    expect(derivePresenceState({ ...QUIET, ...signals })).toBe(state);
  });
});

describe('useRunBeat', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  const mount = (threadId: string, running: boolean, failed = false) =>
    renderHook(
      (props: { threadId: string; running: boolean; failed: boolean }) =>
        useRunBeat(props.threadId, props.running, props.failed),
      { initialProps: { threadId, running, failed } },
    );

  it('has no beat before any run', () => {
    expect(mount('t1', false).result.current).toBeNull();
  });

  it('beats success when a run ends, then falls back', () => {
    const hook = mount('t1', true);
    expect(hook.result.current).toBeNull();
    hook.rerender({ threadId: 't1', running: false, failed: false });
    expect(hook.result.current).toBe('success');
    act(() => {
      vi.advanceTimersByTime(BEAT_MS);
    });
    expect(hook.result.current).toBeNull();
  });

  it('beats error when the run’s last turn failed', () => {
    const hook = mount('t1', true);
    hook.rerender({ threadId: 't1', running: false, failed: true });
    expect(hook.result.current).toBe('error');
  });

  it('keeps the beat when the failure flag changes after the end', () => {
    const hook = mount('t1', true);
    hook.rerender({ threadId: 't1', running: false, failed: false });
    hook.rerender({ threadId: 't1', running: false, failed: true });
    expect(hook.result.current).toBe('success');
    act(() => {
      vi.advanceTimersByTime(BEAT_MS);
    });
    expect(hook.result.current).toBeNull();
  });

  it('drops the first run’s beat as soon as a second run starts', () => {
    const hook = mount('t1', true);
    hook.rerender({ threadId: 't1', running: false, failed: true });
    expect(hook.result.current).toBe('error');
    hook.rerender({ threadId: 't1', running: true, failed: false });
    expect(hook.result.current).toBeNull();
    act(() => {
      vi.advanceTimersByTime(BEAT_MS);
    });
    expect(hook.result.current).toBeNull();
    hook.rerender({ threadId: 't1', running: false, failed: false });
    expect(hook.result.current).toBe('success');
  });

  it('has no beat when the run stops because the operator left its thread', () => {
    const hook = mount('t1', true);
    hook.rerender({ threadId: 't2', running: false, failed: false });
    expect(hook.result.current).toBeNull();
  });

  it('drops a beat when the operator switches thread during it', () => {
    const hook = mount('t1', true);
    hook.rerender({ threadId: 't1', running: false, failed: false });
    hook.rerender({ threadId: 't2', running: false, failed: false });
    expect(hook.result.current).toBeNull();
  });

  it('has no beat when the chat publishes the left run under the new thread for one commit', () => {
    // ExternalStoreChat aborts the old run in an effect, so the first commit of the new thread
    // still says running.
    const hook = mount('t1', true);
    hook.rerender({ threadId: 't2', running: true, failed: false });
    hook.rerender({ threadId: 't2', running: false, failed: false });
    expect(hook.result.current).toBeNull();
  });

  it('beats for a new chat once the server names its thread', () => {
    const hook = mount('', true);
    hook.rerender({ threadId: 't1', running: true, failed: false });
    hook.rerender({ threadId: 't1', running: false, failed: false });
    expect(hook.result.current).toBe('success');
  });
});
