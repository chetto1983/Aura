import { useId } from 'react';
import { CalendarClock } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  TASK_OPENER_ATTRIBUTE,
  useOpenScheduledTask,
} from '../../activity/scheduledTaskSheetContext';
import { kindLabel } from '../../governance/scheduleWords';
import type { DisplayScheduledTask } from './types';
import { Button } from '@/components/ui/button';

/** The small card of a scheduled task, under the answer that made it. */
export function ScheduledTaskCard({ task }: { readonly task: DisplayScheduledTask }) {
  const { t } = useTranslation();
  const open = useOpenScheduledTask();
  const nameId = useId();
  return (
    <article
      aria-labelledby={nameId}
      className="flex w-full min-w-0 flex-col gap-3 md:max-w-[19rem] rounded-[var(--radius-md)] border border-border bg-surface-2 p-4"
    >
      <div className="flex min-w-0 items-start gap-3">
        <CalendarClock aria-hidden="true" className="mt-0.5 size-5 shrink-0 text-text-muted" />
        <div className="min-w-0 flex-1">
          <p
            id={nameId}
            className="line-clamp-3 text-[0.9375rem] font-semibold text-text [overflow-wrap:anywhere]"
          >
            {task.name === '' ? kindLabel(task.kind, t) : task.name}
          </p>
          <p className="text-[0.8125rem] text-text-muted">{t('activity.task.card')}</p>
        </div>
      </div>
      <Button
        type="button"
        variant="secondary"
        aria-describedby={nameId}
        {...{ [TASK_OPENER_ATTRIBUTE]: task.taskId }}
        onClick={() => {
          open(task);
        }}
        className="h-auto min-h-[44px] w-full whitespace-normal px-2 border-transparent bg-surface-3 hover:border-transparent hover:brightness-95"
      >
        {t('activity.task.view')}
      </Button>
    </article>
  );
}
