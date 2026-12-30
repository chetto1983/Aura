import { useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Square } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cancelRun } from '../chat/sseResume';
import { useWorkerStatuses } from '../chat/workers/useWorkerStatuses';
import { queuedWorkerTarget } from '../chat/workers/workerControlApi';
import { isTerminalSwarmStatus, type WorkerStatus } from '../chat/workers/workerStream';
import { ACTIVITY_KEY, type ActivityRow } from './activityApi';
import { dayOf, timeOf } from './activityWords';
import { JobSteps } from './JobSteps';
import { isUnfinished, jobState } from './jobWords';
import { SheetFrame } from './SheetFrame';
import { useActivity } from './useActivity';
import { Button } from '@/components/ui/button';

// The sheet of one background job: its state, since when, its workers' steps, and Stop.

/** A live worker is stopped by its run, a queued one by its queue row; an ended one has neither.
 *  Returns whether a cancel was sent. */
async function stopWorker(conversationId: string, childId: string, status?: WorkerStatus) {
  const target = { conversationId, childId };
  const idempotencyKey = crypto.randomUUID();
  if (status?.run_id !== undefined && status.can_cancel === true) {
    await cancelRun(status.run_id, { target, idempotencyKey });
    return true;
  }
  const queuedTarget = await queuedWorkerTarget(conversationId, childId);
  if (queuedTarget === undefined) return false;
  await cancelRun('', { target, queuedTarget, idempotencyKey });
  return true;
}

export function JobSheet({
  opened,
  onClose,
}: {
  readonly opened: ActivityRow;
  readonly onClose: () => void;
}) {
  const { t, i18n } = useTranslation();
  const client = useQueryClient();
  const { data } = useActivity();
  // The row as the panel last read it; a job older than yesterday keeps what opened the sheet.
  const row =
    data?.days.flatMap((day) => day.rows).find((other) => other.id === opened.id) ?? opened;
  const conversationId = row.conversationId ?? '';
  const children = row.children ?? [];
  const { statuses } = useWorkerStatuses(conversationId);
  const [stop, setStop] = useState<'idle' | 'sending' | 'failed'>('idle');
  /** The row's state when a cancel was accepted: the button stays down until it changes. */
  const [stoppedAt, setStoppedAt] = useState<string>();
  const pressed = stop === 'sending' || (stoppedAt !== undefined && stoppedAt === row.status);
  // A worker that waits for an answer cannot be stopped yet: its card is what ends it.
  const stoppable =
    isUnfinished(row) &&
    (row.status === 'running' ||
      children.some((child) => {
        const status = statuses.get(child)?.status;
        return (
          status !== undefined && status !== 'needs_user_input' && !isTerminalSwarmStatus(status)
        );
      }));
  const stopAll = () => {
    setStop('sending');
    void Promise.allSettled(
      children.map((child) => stopWorker(conversationId, child, statuses.get(child))),
    ).then((results) => {
      const sent = results.some((result) => result.status === 'fulfilled' && result.value);
      const refused = results.some((result) => result.status === 'rejected');
      setStop(sent && !refused ? 'idle' : 'failed');
      if (sent && !refused) setStoppedAt(row.status);
      void client.invalidateQueries({ queryKey: [ACTIVITY_KEY] });
    });
  };
  const timeZone = data?.timeZone ?? 'UTC';

  return (
    <SheetFrame
      name={row.title ?? ''}
      state={
        <p className="text-[0.875rem] text-text-muted">
          {t(jobState(row).key)} · {dayOf(row.at, timeZone, i18n.language)},{' '}
          {timeOf(row.at, timeZone, i18n.language)}
        </p>
      }
      onClose={onClose}
    >
      <JobSteps
        conversationId={conversationId}
        childIds={children}
        statuses={statuses}
        unfinished={isUnfinished(row)}
      />
      {stop === 'failed' ? (
        <p role="alert" className="text-[0.875rem] text-danger">
          {t('chat.clear.failed')}
        </p>
      ) : null}
      {stoppable ? (
        <Button
          type="button"
          variant="outline"
          disabled={pressed}
          onClick={stopAll}
          className="min-h-11 gap-2 text-danger"
        >
          <Square className="size-4" aria-hidden="true" />
          {t('activity.job.stop')}
        </Button>
      ) : null}
    </SheetFrame>
  );
}
