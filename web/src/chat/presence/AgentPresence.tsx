import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AuraAvatar } from '../avatar/AuraAvatar';
import { PRESENCE_POSES } from '../avatar/poses';
import { formatElapsed } from '../durationFormat';
import { liveWorkerStatus, useWatchWorker } from '../workers/workerWatchControls';
import { useChatActivity } from './chatActivity';
import { derivePresenceState, useThreadRun, type PresenceState } from './presenceState';
import { useNow } from '@/lib/useNow';

// AgentPresence — Aura's face, name and state at the left of the chat's toolbar row. The face
// is the pose of the state, cropped to a disc on the accent plate; the line says the state in
// words, which is what assistive tech hears. While Aura works, the line counts the seconds
// from the moment it started showing them, out of the live region, which would otherwise
// interrupt every second.

function lineKey(state: PresenceState) {
  switch (state) {
    case 'working':
      return 'chat.presence.working';
    case 'awaiting-approval':
      return 'chat.presence.awaitingApproval';
    case 'needs-input':
      return 'chat.presence.needsInput';
    case 'queued':
      return 'chat.presence.queued';
    case 'success':
      return 'chat.presence.success';
    case 'error':
      return 'chat.presence.error';
    case 'idle':
      return 'chat.presence.idle';
  }
}

/** Mounted for the whole run, so a question or a wait inside it does not restart the count. */
function Elapsed({ shown }: { readonly shown: boolean }) {
  const { i18n, t } = useTranslation();
  const [startedAt] = useState(() => Date.now());
  const now = useNow(1000);
  if (!shown) return null;
  const wholeSeconds = Math.floor((now - startedAt) / 1000) * 1000;
  return (
    <span
      aria-hidden="true"
      data-testid="presence-elapsed"
      className="shrink-0 whitespace-nowrap text-text-faint tabular-nums"
    >
      {formatElapsed(wholeSeconds, i18n.resolvedLanguage ?? i18n.language, t)}
    </span>
  );
}

export function AgentPresence() {
  const { t } = useTranslation();
  const activity = useChatActivity();
  const { workers, statuses } = useWatchWorker();
  const run = useThreadRun(activity.threadId, activity.running, activity.lastTurnFailed);
  const workerStatuses = workers.map((worker) => liveWorkerStatus(worker, statuses));
  const workerRunning = workerStatuses.includes('running');
  const state = derivePresenceState({
    running: run.running,
    approvalPending: activity.approvalPending,
    questionPending: activity.questionPending,
    workerRunning,
    workerAsking: workerStatuses.includes('needs_user_input'),
    workerQueued: workerStatuses.includes('queued'),
    beat: run.beat,
  });

  return (
    <div className="aura-presence" data-state={state} data-testid="agent-presence">
      <span className="aura-presence__disc">
        <AuraAvatar pose={state} poses={PRESENCE_POSES} crop="head" />
      </span>
      <span className="flex min-w-0 flex-col">
        <span className="font-display text-[0.9375rem] leading-tight text-text">
          {t('chat.presence.name')}
        </span>
        <span className="flex min-w-0 items-center gap-1.5 text-[0.75rem] leading-tight text-text-muted">
          <span aria-hidden="true" className="aura-presence__dot" />
          <span role="status" className="truncate">
            {t(lineKey(state))}
          </span>
          {run.running || workerRunning ? <Elapsed shown={state === 'working'} /> : null}
        </span>
      </span>
    </div>
  );
}
