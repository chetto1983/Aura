import { useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Square } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { APPROVALS_KEY } from '../approvals/useApprovals';
import { useWorkerStatuses } from '../chat/workers/useWorkerStatuses';
import { ACTIVITY_KEY, stopJob, type ActivityRow } from './activityApi';
import { dayOf, timeOf } from './activityWords';
import { JobSteps } from './JobSteps';
import { isUnfinished, jobState } from './jobWords';
import { SheetFrame } from './SheetFrame';
import { useActivity } from './useActivity';
import { Button } from '@/components/ui/button';

// The sheet of one background job: its state, since when, its workers' steps, and Stop.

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
  /** The row's state when a stop was accepted: the button stays down until it changes. */
  const [stoppedAt, setStoppedAt] = useState<string>();
  const pressed = stop === 'sending' || (stoppedAt !== undefined && stoppedAt === row.status);
  const stopAll = async () => {
    setStop('sending');
    try {
      await stopJob(conversationId, row.id);
      setStop('idle');
      setStoppedAt(row.status);
    } catch {
      setStop('failed');
    }
    // A stopped worker's question is closed with it.
    for (const key of [ACTIVITY_KEY, APPROVALS_KEY]) {
      void client.invalidateQueries({ queryKey: [key] });
    }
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
      {isUnfinished(row) ? (
        <Button
          type="button"
          variant="outline"
          disabled={pressed}
          onClick={() => void stopAll()}
          className="min-h-11 gap-2 text-danger"
        >
          <Square className="size-4" aria-hidden="true" />
          {t('activity.job.stop')}
        </Button>
      ) : null}
    </SheetFrame>
  );
}
