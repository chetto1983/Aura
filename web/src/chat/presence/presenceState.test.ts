import { act, renderHook } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  BEAT_MS,
  PARK_HOLD_MS,
  derivePresenceState,
  useThreadRun,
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
  parked: false,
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
    ['a parked run', { parked: true }, 'working'],
    ['an approval over a parked run', { parked: true, approvalPending: true }, 'awaiting-approval'],
    ['a question over a parked run', { parked: true, questionPending: true }, 'needs-input'],
    ['the success beat over a parked run', { parked: true, beat: 'success' }, 'success'],
    ['the error beat over a parked run', { parked: true, beat: 'error' }, 'error'],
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

describe('useThreadRun', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  interface Snapshot {
    readonly threadId: string;
    readonly running: boolean;
    readonly runThreadId: string;
    readonly lastTurnFailed: boolean;
    readonly lastTurnParked: boolean;
    readonly approvalPending: boolean;
    readonly questionPending: boolean;
  }

  /** What the chat publishes: the thread on screen, whether a run runs, and the run's thread. */
  const at = (
    threadId: string,
    running: boolean,
    runThreadId = threadId,
    failed = false,
    parked = false,
    approvalPending = false,
    questionPending = false,
  ) => ({
    threadId,
    running,
    runThreadId,
    lastTurnFailed: failed,
    lastTurnParked: parked,
    approvalPending,
    questionPending,
  });

  const mount = (first: Snapshot) =>
    renderHook((props: Snapshot) => useThreadRun(props), { initialProps: first });

  it('has no beat before any run', () => {
    expect(mount(at('t1', false)).result.current.beat).toBeNull();
  });

  it('beats success when a run ends, then falls back', () => {
    const hook = mount(at('t1', true));
    expect(hook.result.current.beat).toBeNull();
    hook.rerender(at('t1', false));
    expect(hook.result.current.beat).toBe('success');
    act(() => {
      vi.advanceTimersByTime(BEAT_MS);
    });
    expect(hook.result.current.beat).toBeNull();
  });

  it('beats error when the run’s last turn failed', () => {
    const hook = mount(at('t1', true));
    hook.rerender(at('t1', false, 't1', true));
    expect(hook.result.current.beat).toBe('error');
  });

  it('has no beat when the run parked on an approval, and a success when it resumes and ends', () => {
    const hook = mount(at('t1', true));
    hook.rerender(at('t1', false, 't1', false, true));
    expect(hook.result.current.beat).toBeNull();
    hook.rerender(at('t1', true, 't1', false, true));
    expect(hook.result.current.beat).toBeNull();
    hook.rerender(at('t1', false));
    expect(hook.result.current.beat).toBe('success');
  });

  it('beats error, not nothing, when a failed turn is also not parked', () => {
    const hook = mount(at('t1', true));
    hook.rerender(at('t1', false, 't1', true, false));
    expect(hook.result.current.beat).toBe('error');
  });

  it('keeps the beat when the failure flag changes after the end', () => {
    const hook = mount(at('t1', true));
    hook.rerender(at('t1', false));
    hook.rerender(at('t1', false, 't1', true));
    expect(hook.result.current.beat).toBe('success');
    act(() => {
      vi.advanceTimersByTime(BEAT_MS);
    });
    expect(hook.result.current.beat).toBeNull();
  });

  it('drops the first run’s beat as soon as a second run starts', () => {
    const hook = mount(at('t1', true));
    hook.rerender(at('t1', false, 't1', true));
    expect(hook.result.current.beat).toBe('error');
    hook.rerender(at('t1', true));
    expect(hook.result.current.beat).toBeNull();
    act(() => {
      vi.advanceTimersByTime(BEAT_MS);
    });
    expect(hook.result.current.beat).toBeNull();
    hook.rerender(at('t1', false));
    expect(hook.result.current.beat).toBe('success');
  });

  it('has no beat when the run stops because the operator left its thread', () => {
    const hook = mount(at('t1', true));
    hook.rerender(at('t2', false, 't1'));
    expect(hook.result.current.beat).toBeNull();
  });

  it('drops a beat when the operator switches thread during it', () => {
    const hook = mount(at('t1', true));
    hook.rerender(at('t1', false));
    hook.rerender(at('t2', false, 't1'));
    expect(hook.result.current.beat).toBeNull();
  });

  it('has no beat when the chat publishes the left run under the new thread for one commit', () => {
    // ExternalStoreChat aborts the old run in an effect, so the first commit of the new thread
    // still says running.
    const hook = mount(at('t1', true));
    hook.rerender(at('t2', true, 't1'));
    expect(hook.result.current.running).toBe(false);
    hook.rerender(at('t2', false, 't1'));
    expect(hook.result.current.beat).toBeNull();
  });

  it('beats for a new chat once the server names its thread', () => {
    const hook = mount(at('', true));
    hook.rerender(at('t1', true));
    expect(hook.result.current.running).toBe(true);
    hook.rerender(at('t1', false));
    expect(hook.result.current.beat).toBe('success');
  });

  it('gives a thread opened while a new chat is created neither the run nor its end', () => {
    // The operator selects an existing thread before onEnsureThread resolves: the chat still
    // says running for one commit, then aborts the run it left.
    const hook = mount(at('', true));
    hook.rerender(at('b', true, ''));
    expect(hook.result.current.running).toBe(false);
    hook.rerender(at('b', false, ''));
    expect(hook.result.current.beat).toBeNull();
  });

  it('runs in the thread the run started in', () => {
    expect(mount(at('t1', true)).result.current.running).toBe(true);
  });

  describe('the hold of a parked run', () => {
    const parkedEnd = () => {
      const hook = mount(at('t1', true));
      hook.rerender(at('t1', false, 't1', false, true));
      return hook;
    };

    it('holds working at a parked end, until the approval arrives', () => {
      const hook = parkedEnd();
      expect(hook.result.current.parked).toBe(true);
      expect(hook.result.current.beat).toBeNull();
      hook.rerender(at('t1', false, 't1', false, true, true));
      expect(hook.result.current.parked).toBe(false);
    });

    it('lets a question end the hold too', () => {
      const hook = parkedEnd();
      hook.rerender(at('t1', false, 't1', false, true, false, true));
      expect(hook.result.current.parked).toBe(false);
    });

    it('keeps the hold of one thread when another thread shows an approval', () => {
      const hook = parkedEnd();
      hook.rerender(at('t2', false, 't1', false, false, true));
      expect(hook.result.current.parked).toBe(false);
      hook.rerender(at('t1', false, 't1', false, true));
      expect(hook.result.current.parked).toBe(true);
    });

    it('does not hold when the card is already there at the end', () => {
      const hook = mount(at('t1', true));
      hook.rerender(at('t1', false, 't1', false, true, true));
      expect(hook.result.current.parked).toBe(false);
    });

    it('does not hold again when the approval is answered', () => {
      const hook = parkedEnd();
      hook.rerender(at('t1', false, 't1', false, true, true));
      hook.rerender(at('t1', false, 't1', false, true));
      expect(hook.result.current.parked).toBe(false);
    });

    it('falls back after PARK_HOLD_MS when the card never arrives', () => {
      const hook = parkedEnd();
      act(() => {
        vi.advanceTimersByTime(PARK_HOLD_MS - 1);
      });
      expect(hook.result.current.parked).toBe(true);
      act(() => {
        vi.advanceTimersByTime(1);
      });
      expect(hook.result.current.parked).toBe(false);
    });

    it('is replaced by the run itself when a new run starts within 100 ms', () => {
      const hook = parkedEnd();
      act(() => {
        vi.advanceTimersByTime(100);
      });
      hook.rerender(at('t1', true, 't1', false, true));
      expect(hook.result.current.parked).toBe(false);
      expect(hook.result.current.running).toBe(true);
      hook.rerender(at('t1', false));
      expect(hook.result.current.parked).toBe(false);
      expect(hook.result.current.beat).toBe('success');
    });

    it('does not hold the thread the operator switched to, and not a failed end', () => {
      const hook = parkedEnd();
      hook.rerender(at('t2', false, 't1'));
      expect(hook.result.current.parked).toBe(false);
      const failed = mount(at('t1', true));
      failed.rerender(at('t1', false, 't1', true, true));
      expect(failed.result.current.parked).toBe(false);
      expect(failed.result.current.beat).toBe('error');
    });

    it('holds nothing for a run that parked while its thread was left', () => {
      const hook = mount(at('t1', true));
      hook.rerender(at('t2', false, 't1', false, true));
      expect(hook.result.current.parked).toBe(false);
    });

    it('leaves no timer behind on unmount', () => {
      const hook = parkedEnd();
      hook.unmount();
      expect(vi.getTimerCount()).toBe(0);
    });
  });
});
