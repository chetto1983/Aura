import { useEffect, useState } from 'react';
import type { PRESENCE_POSES } from '../avatar/poses';

// What the chat presence shows: one ranked rule over the signals the cockpit already holds
// (spec 2026-12-17-aura-avatar-design.md, "LibreChat / Hermes"). The order is Hermes's
// derive_pet_state with one change: a pending approval or question outranks the success beat,
// because a run that parks on an approval ends its stream, and "done" would then be false.

export type PresenceState = (typeof PRESENCE_POSES)[number];

/** The moment a run ends, shown for BEAT_MS before the steady state returns. */
export type RunBeat = 'success' | 'error';

export const BEAT_MS = 1600;

export interface PresenceSignals {
  readonly running: boolean;
  readonly approvalPending: boolean;
  readonly questionPending: boolean;
  readonly workerRunning: boolean;
  readonly workerAsking: boolean;
  readonly workerQueued: boolean;
  readonly beat: RunBeat | null;
}

export function derivePresenceState(signals: PresenceSignals): PresenceState {
  const ranked: readonly (readonly [boolean, PresenceState])[] = [
    [signals.beat === 'error', 'error'],
    [signals.approvalPending, 'awaiting-approval'],
    [signals.questionPending || signals.workerAsking, 'needs-input'],
    [signals.beat === 'success', 'success'],
    [signals.running || signals.workerRunning, 'working'],
    [signals.workerQueued, 'queued'],
  ];
  return ranked.find(([shown]) => shown)?.[1] ?? 'idle';
}

interface ThreadBeat {
  readonly kind: RunBeat;
  readonly threadId: string;
}

interface RunTrack {
  readonly running: boolean;
  /** The thread the current run belongs to, while it runs. */
  readonly runThread: string | null;
  readonly beat: ThreadBeat | null;
}

export interface ThreadRun {
  /** Whether a run of this thread is running. */
  readonly running: boolean;
  readonly beat: RunBeat | null;
}

/**
 * The chat's run as this thread sees it. `running` holds only for a run that belongs to the
 * thread: the chat publishes the run it left for one commit after a thread switch. `beat` is
 * the moment the thread's run ended: error when its last turn failed, success otherwise, for
 * BEAT_MS. A new run clears it at once, and a run that stops because the operator left its
 * thread has no beat: nothing finished there that they saw.
 */
export function useThreadRun(threadId: string, running: boolean, failed: boolean): ThreadRun {
  const [track, setTrack] = useState<RunTrack>(() => ({
    running,
    runThread: running ? threadId : null,
    beat: null,
  }));

  // Adjusted during render, not in an effect (react.dev, "Adjusting some state when a prop
  // changes"). `failed` is read only at the end of a run: the messages that decide it change
  // after the end too (a history refresh), and must not rewrite the beat already shown.
  // A run belongs to the thread it started in. The one exception is a new chat, whose thread
  // the server names mid-run (''); any other thread change means the operator left the run.
  const adopts = track.runThread === '' && threadId !== '';
  if (running && (!track.running || adopts)) {
    setTrack({ running, runThread: threadId, beat: null });
  } else if (!running && track.running) {
    const endedHere = track.runThread === threadId;
    setTrack({
      running,
      runThread: null,
      beat: endedHere ? { kind: failed ? 'error' : 'success', threadId } : null,
    });
  }

  const { beat } = track;
  useEffect(() => {
    if (beat === null) return undefined;
    const timer = window.setTimeout(() => {
      setTrack((current) => (current.beat === beat ? { ...current, beat: null } : current));
    }, BEAT_MS);
    return () => {
      window.clearTimeout(timer);
    };
  }, [beat]);

  return {
    running: running && track.runThread === threadId,
    beat: beat?.threadId === threadId ? beat.kind : null,
  };
}
