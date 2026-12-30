import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { readSchedule } from '../governance/scheduleForm';
import { fetchSchedulerTasks } from '../governance/schedulerApi';
import { kindLabel } from '../governance/scheduleWords';
import { SCHEDULER_QUERY_KEY } from '../governance/useSchedulerMutations';
import { ScheduledTaskDetails } from './ScheduledTaskDetails';
import type { OpenedTask } from './scheduledTaskSheetContext';
import { askedName } from './scheduledTaskState';
import { SheetFrame } from './SheetFrame';

// The sheet of one scheduled task, opened by its card and by the activity panel's rows.

const REFRESH_MS = 5_000;

export function ScheduledTaskSheet({
  task,
  onClose,
}: {
  readonly task: OpenedTask;
  readonly onClose: () => void;
}) {
  const { t } = useTranslation();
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

  return (
    <SheetFrame name={name} caption={t('activity.task.sheet')} onClose={onClose}>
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
    </SheetFrame>
  );
}
