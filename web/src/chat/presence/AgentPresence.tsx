import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { present } from '../../activity/activityWords';
import { useActivity } from '../../activity/useActivity';
import { AuraLoop } from '../avatar/AuraLoop';
import { formatElapsed } from '../durationFormat';
import { useChatActivity } from './chatActivity';
import { derivePresenceState, useThreadRun, type PresenceState } from './presenceState';
import { useNow } from '@/lib/useNow';
import { useAnimateAura } from '@/theme/animate';

// AgentPresence — Aura in 3D at the centre of the chat's header, or at the head of the Activity
// panel while that shows: the loop of the state in a disc, and under it one line. The line says
// the state in words, which is what assistive tech hears, in a live region that is visually
// hidden in idle; there the visible line is the name, out of the accessibility tree, so a screen
// reader never hears "Aura" on each return to idle. While Aura works, the line counts the
// seconds from the moment it started showing them, out of the live region, which would
// otherwise interrupt every second. While only a background job runs, the line says its title, or
// how many run: the jobs are the Activity panel's own, so the figure says them on every device.

function lineKey(state: PresenceState) {
  switch (state) {
    case 'working':
      return 'chat.presence.working';
    case 'awaiting-approval':
      return 'chat.presence.awaitingApproval';
    case 'needs-input':
      return 'chat.presence.needsInput';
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

export interface AgentPresenceProps {
  /** Both present: the disc is the button that opens the Activity panel. */
  readonly activityActive?: boolean;
  readonly onActivityToggle?: () => void;
  /** 'panel' sits at the head of the Activity panel, off the controls' grid; 'bar' is the
   *  phone bar's avatar, whose words are heard and not shown. */
  readonly variant?: 'controls' | 'panel' | 'bar';
  /** 'bar' only: the button's name, which carries the count, and what it opens. */
  readonly label?: string;
  readonly onOpen?: () => void;
  /** 'bar' only: another presence is announcing. */
  readonly quiet?: boolean;
  /** 'panel' only: her name is written above, so the line says the state in idle too. */
  readonly titled?: boolean;
}

export function AgentPresence({
  activityActive,
  onActivityToggle,
  variant = 'controls',
  label,
  onOpen,
  quiet = false,
  titled = false,
}: AgentPresenceProps) {
  const { t } = useTranslation();
  const activity = useChatActivity();
  // An unfinished job stands under today.
  const today = useActivity().data?.days[0]?.rows ?? [];
  const jobs = today.filter((row) => row.kind === 'job');
  const atWork = jobs.filter((row) => row.status === 'running');
  const still = !useAnimateAura();
  const run = useThreadRun(activity);
  const state = derivePresenceState({
    running: run.running,
    approvalPending: activity.approvalPending,
    questionPending: activity.questionPending,
    workerRunning: atWork.length > 0,
    workerAsking: jobs.some((row) => row.status === 'waiting'),
    parked: run.parked,
    beat: run.beat,
  });

  const idle = state === 'idle';
  const onJobs = state === 'working' && !run.running && !run.parked && atWork.length > 0;
  const title = atWork.length === 1 ? atWork[0]?.title : undefined;
  let words = t(lineKey(state));
  if (onJobs && atWork.length > 1) words = t('activity.job.count', { count: atWork.length });
  else if (onJobs && present(title)) words = title;
  if (variant === 'bar') {
    return (
      <div
        className="aura-presence"
        data-state={state}
        data-variant={variant}
        data-testid="agent-presence"
      >
        <button
          type="button"
          aria-label={label}
          aria-haspopup="dialog"
          onClick={onOpen}
          className="aura-presence__disc rounded-full focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-text"
        >
          <AuraLoop state={state} still={still} />
        </button>
        <span role={quiet ? undefined : 'status'} className="sr-only">
          {words}
        </span>
        {idle ? null : <span aria-hidden="true" className="aura-presence__dot" />}
      </div>
    );
  }
  const named = idle && !titled;
  return (
    <div
      className="aura-presence"
      data-state={state}
      data-variant={variant}
      data-testid="agent-presence"
    >
      <span className="aura-presence__disc">
        {activityActive !== undefined && onActivityToggle !== undefined ? (
          <button
            type="button"
            aria-label={t('activity.toggleAria')}
            aria-pressed={activityActive}
            onClick={onActivityToggle}
            className="block rounded-full focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-text"
          >
            <AuraLoop state={state} still={still} />
          </button>
        ) : (
          <AuraLoop state={state} still={still} />
        )}
      </span>
      <span className="aura-presence__line flex min-w-0 items-center gap-1.5 text-[0.75rem] leading-tight text-text-muted">
        <span aria-hidden="true" className="aura-presence__dot" />
        {named ? (
          <span aria-hidden="true" className="truncate font-display text-text">
            {t('chat.presence.name')}
          </span>
        ) : null}
        <span role="status" className={named ? 'sr-only' : 'truncate'}>
          {words}
        </span>
        {run.running ? <Elapsed shown={state === 'working'} /> : null}
      </span>
    </div>
  );
}
