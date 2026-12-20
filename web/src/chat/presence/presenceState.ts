import { useEffect, useState } from 'react';
import type { ChatActivity } from './chatActivity';

// What the chat presence shows: one ranked rule over the signals the cockpit already holds
// (spec 2026-12-17-aura-avatar-design.md, "LibreChat / Hermes"). The order is Hermes's
// derive_pet_state with one change: a pending approval or question outranks the success beat,
// because a run that parks on an approval ends its stream, and "done" would then be false.

export type PresenceState =
  'idle' | 'working' | 'awaiting-approval' | 'needs-input' | 'queued' | 'success' | 'error';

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
  readonly beat: ThreadBeat | null;
}

export interface ThreadRun {
  /** Whether a run of this thread is running. */
  readonly running: boolean;
  readonly beat: RunBeat | null;
}

/**
 * The chat's run as this thread sees it. A run belongs to the thread the chat names for it
 * (`runThreadId`), never to whichever thread is on screen: after a switch the chat still
 * publishes the run it left for one commit, and a new chat's run is created while the
 * operator may open another thread. `beat` is the moment the thread's run ended: error when
 * its last turn failed, success otherwise, for BEAT_MS. A new run clears it at once, and a run
 * that stops because the operator left its thread has no beat: nothing finished there that
 * they saw.
 */
export function useThreadRun({
  threadId,
  running,
  runThreadId,
  lastTurnFailed,
  lastTurnParked,
}: Pick<
  ChatActivity,
  'threadId' | 'running' | 'runThreadId' | 'lastTurnFailed' | 'lastTurnParked'
>): ThreadRun {
  const [track, setTrack] = useState<RunTrack>(() => ({ running, beat: null }));
  const ownsRun = runThreadId === threadId;

  // Adjusted during render, not in an effect (react.dev, "Adjusting some state when a prop
  // changes"). `lastTurnFailed` and `lastTurnParked` are read only at the end of a run: the
  // messages that decide them change after the end too (a history refresh), and must not rewrite
  // the beat already shown. A parked run has no beat: it did not finish, and the approval query
  // that says so lands later than the stream's end.
  if (running && !track.running) {
    setTrack({ running, beat: null });
  } else if (!running && track.running) {
    const kind: RunBeat = lastTurnFailed ? 'error' : 'success';
    setTrack({
      running,
      beat: ownsRun && (lastTurnFailed || !lastTurnParked) ? { kind, threadId } : null,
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
    running: running && ownsRun,
    beat: beat?.threadId === threadId ? beat.kind : null,
  };
}
