import { type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { readSchedule } from '../governance/scheduleForm';
import { fetchSchedulerTasks } from '../governance/schedulerApi';
import { kindLabel } from '../governance/scheduleWords';
import { SCHEDULER_QUERY_KEY } from '../governance/useSchedulerMutations';
import { usePhoneShell } from '../shell/breakpoints';
import { Drawer } from '../shell/Drawer';
import { ScheduledTaskDetails } from './ScheduledTaskDetails';
import type { OpenedTask } from './scheduledTaskSheetContext';
import { askedName } from './scheduledTaskState';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog';

// The sheet of one scheduled task, opened by its card and by the activity panel's rows: in the
// middle of the page, and from the bottom on a phone.

const REFRESH_MS = 5_000;

export function ScheduledTaskSheet({
  task,
  onClose,
}: {
  readonly task: OpenedTask;
  readonly onClose: () => void;
}) {
  const { t } = useTranslation();
  const phone = usePhoneShell();
  // The board's own list: it holds the tasks that still fire or could, so one that is missing
  // ran or was deleted.
  const list = useQuery({
    queryKey: SCHEDULER_QUERY_KEY,
    queryFn: fetchSchedulerTasks,
    retry: false,
    refetchInterval: REFRESH_MS,
    refetchOnWindowFocus: 'always',
  });
  const row = list.data?.find((candidate) => candidate.ID === task.taskId) ?? task.row;
  // A message's row is named by its title only: the opener knows whether its words still hold.
  const asked = (row === undefined ? '' : askedName(row)) || task.name;
  const name = asked || kindLabel(row?.Kind ?? task.kind, t);
  // A list kept from before may not hold a task made since.
  const gone = row === undefined && list.isFetchedAfterMount && !list.isError;

  const body = (heading: ReactNode) => (
    <div className="flex min-w-0 flex-col gap-4">
      <header className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <p className="text-[0.8125rem] text-text-muted">{t('activity.task.sheet')}</p>
          {heading}
        </div>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          onClick={onClose}
          aria-label={t('governance.closeAria')}
          className="size-[44px] shrink-0 text-text-muted hover:text-text"
        >
          <X data-icon aria-hidden="true" />
        </Button>
      </header>
      {row !== undefined || gone ? (
        <ScheduledTaskDetails
          task={task}
          row={row}
          name={name}
          named={asked !== ''}
          readAt={list.dataUpdatedAt}
          {...(row === undefined ? {} : { schedule: readSchedule(row) })}
        />
      ) : list.isError ? (
        <p role="alert" className="text-[0.9375rem] text-danger">
          {t('governance.error')}
        </p>
      ) : (
        <p role="status" className="text-[0.9375rem] text-text-muted">
          {t('governance.loading')}
        </p>
      )}
    </div>
  );
  const nameClass = 'font-display text-[1.25rem] font-semibold text-text [overflow-wrap:anywhere]';

  if (phone) {
    return (
      <Drawer open side="bottom" hideHeader title={name} onClose={onClose}>
        <div className="px-4 pb-4">{body(<h2 className={nameClass}>{name}</h2>)}</div>
      </Drawer>
    );
  }
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent
        showCloseButton={false}
        aria-modal="true"
        aria-describedby={undefined}
        className="max-h-[calc(100dvh-2rem)] w-[calc(100vw-2rem)] max-w-md overflow-y-auto"
      >
        {body(<DialogTitle className={nameClass}>{name}</DialogTitle>)}
      </DialogContent>
    </Dialog>
  );
}
