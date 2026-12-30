import { useId, useRef, useState } from 'react';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { Play, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { ScheduleForm } from '../governance/scheduleForm';
import { fetchSchedulerRuns, type SchedulerTask } from '../governance/schedulerApi';
import { runWords, scheduleWords, statusLabel } from '../governance/scheduleWords';
import {
  useCancelTask,
  usePauseTask,
  useResumeTask,
  useRunTask,
} from '../governance/useSchedulerMutations';
import type { OpenedTask } from './scheduledTaskSheetContext';
import { controlsOf, goneWord } from './scheduledTaskState';
import { useStarting } from './useStarting';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';

// A task's sheet under its name: when it runs, its switch, the last times it ran, and the verbs.

const RUNS_PAGE = 5;
const REFRESH_MS = 5_000;

const RUN_WORDS: Readonly<Record<string, string>> = {
  completed: 'activity.task.completed',
  failed: 'activity.task.failed',
  running: 'activity.running',
  unknown_recovery: 'activity.interrupted',
};

/** `row` is the task as it is listed, undefined for one that is gone. */
export function ScheduledTaskDetails({
  task,
  row,
  schedule,
  name,
  named,
  readAt,
}: {
  readonly task: OpenedTask;
  readonly row: SchedulerTask | undefined;
  readonly schedule?: ScheduleForm;
  readonly name: string;
  /** Whether the name is the task's own, and not only its kind's. */
  readonly named: boolean;
  /** When the list was last read: the time its tasks are judged at. */
  readonly readAt: number;
}) {
  const { t, i18n } = useTranslation();
  const switchId = useId();
  const [limit, setLimit] = useState(RUNS_PAGE);
  const [asking, setAsking] = useState(false);
  const remove = useRef<HTMLButtonElement>(null);
  const top = useRef<HTMLDivElement>(null);
  const run = useRunTask('always');
  const pause = usePauseTask('always');
  const resume = useResumeTask('always');
  const cancel = useCancelTask('always');
  const runs = useQuery({
    // Its own key: the board keeps a page of exactly `limit` under this one without 'sheet'.
    queryKey: ['governance', 'scheduler', 'runs', task.taskId, 'sheet', limit],
    // One more than is shown says whether there are more.
    queryFn: () => fetchSchedulerRuns(task.taskId, limit + 1, 0),
    enabled: row !== undefined,
    retry: false,
    placeholderData: keepPreviousData,
    refetchInterval: REFRESH_MS,
  });

  const ended = cancel.isSuccess
    ? 'deleted'
    : row === undefined
      ? goneWord(task, run.isSuccess, readAt)
      : controlsOf(row, runs.data, readAt).finished
        ? 'finished'
        : undefined;
  const controls = row === undefined || ended ? undefined : controlsOf(row, runs.data, readAt);
  const failed = [run, pause, resume, cancel].some((verb) => verb.isError);
  // Only a failure is forgotten: a verb on its way, or done, still says what it did.
  const act = (start: () => void) => {
    for (const verb of [run, pause, resume, cancel]) if (verb.isError) verb.reset();
    start();
  };
  const starting = useStarting(runs.data);
  // A press before the first read could not tell its own run from an old one. A failed read is
  // not waited for: isError would clear while it is tried again.
  const unread = runs.data === undefined && !runs.isFetched;
  const switching = pause.isPending || resume.isPending;
  const when =
    row === undefined || schedule === undefined
      ? ''
      : [
          scheduleWords(schedule, i18n.language, t),
          schedule.preset === 'once' ? runWords(row.RunAt, row.TZ, i18n.language) : '',
        ]
          .filter(Boolean)
          .join(' · ');
  // A switch says on and off by itself; what else stops a task is said in words.
  const state =
    row === undefined ||
    ended ||
    row.Status === 'active' ||
    (controls?.on === false && row.PausedReason === 'operator')
      ? ''
      : statusLabel(row, t);
  const times = runs.data?.slice(0, limit) ?? [];

  return (
    <div ref={top} tabIndex={-1} className="flex flex-col gap-4 outline-none">
      {when === '' ? null : <p className="text-[0.9375rem] text-text">{when}</p>}
      {state === '' ? null : <p className="text-[0.8125rem] text-text-muted">{state}</p>}
      {ended ? (
        <p role="status" className="text-[0.9375rem] font-semibold text-text-muted">
          {t(`activity.task.${ended}`)}
        </p>
      ) : null}
      {controls?.on === undefined ? null : (
        <Label htmlFor={switchId} className="min-h-[44px] cursor-pointer justify-between gap-3">
          <span className="text-[0.9375rem] font-semibold text-text">{t('activity.task.on')}</span>
          <Switch
            id={switchId}
            size="lg"
            checked={switching ? resume.isPending : controls.on}
            disabled={switching}
            onCheckedChange={(next) => {
              act(() => {
                (next ? resume : pause).mutate(task.taskId);
              });
            }}
            className="data-[state=checked]:bg-info"
          />
        </Label>
      )}
      {failed && !ended ? (
        <p role="alert" className="text-[0.8125rem] text-danger">
          {t('activity.task.actionFailed')}
        </p>
      ) : null}
      {row === undefined ? null : (
        <section className="flex flex-col gap-1">
          <h3 className="text-[0.8125rem] font-semibold text-text-muted">
            {t('activity.task.pastRuns')}
          </h3>
          {runs.isError ? (
            <p role="alert" className="text-[0.9375rem] text-danger">
              {t('governance.error')}
            </p>
          ) : times.length === 0 ? (
            <p className="text-[0.9375rem] text-text-muted">
              {t(runs.isPending ? 'governance.loading' : 'activity.empty')}
            </p>
          ) : (
            <ul className="divide-y divide-border">
              {times.map((time) => (
                <li key={time.ID} className="flex justify-between gap-3 py-1.5 text-[0.9375rem]">
                  <span className="tabular-nums text-text">
                    {runWords(time.StartedAt, row.TZ, i18n.language)}
                  </span>
                  <span className="text-text-muted">
                    {t(RUN_WORDS[time.Status] ?? 'activity.interrupted')}
                  </span>
                </li>
              ))}
            </ul>
          )}
          {(runs.data?.length ?? 0) > limit ? (
            <Button
              type="button"
              variant="ghost"
              onClick={() => {
                setLimit((shown) => shown + RUNS_PAGE);
              }}
              className="min-h-[44px] self-start px-0"
            >
              {t('activity.task.seeMore')}
            </Button>
          ) : null}
        </section>
      )}
      {controls?.run ? (
        <Button
          type="button"
          variant="secondary"
          disabled={run.isPending || starting.on || unread}
          onClick={() => {
            starting.begin();
            act(() => {
              run.mutate(task.taskId, { onError: starting.end });
            });
          }}
          className="min-h-[44px] w-full"
        >
          {run.isPending ? <Spinner /> : <Play aria-hidden="true" />}
          {t(starting.on ? 'activity.task.starting' : 'activity.task.runNow')}
        </Button>
      ) : null}
      {controls?.remove ? (
        <Button
          ref={remove}
          type="button"
          variant="ghost"
          disabled={cancel.isPending}
          onClick={() => {
            setAsking(true);
          }}
          className="min-h-[44px] w-full text-danger hover:text-danger"
        >
          {cancel.isPending ? <Spinner /> : <Trash2 aria-hidden="true" />}
          {t('activity.task.delete')}
        </Button>
      ) : null}
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={
          // A name can be a whole message, or an address with no place to break.
          <span className="line-clamp-3 wrap-anywhere">
            {named ? t('activity.task.deleteAsk', { name }) : t('activity.task.deleteAskUnnamed')}
          </span>
        }
        description={t('activity.task.deleteBody')}
        cancelLabel={t('activity.task.keep')}
        confirmLabel={t('activity.task.delete')}
        // The button that asked may be gone with the task.
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          (cancel.isIdle ? remove.current : top.current)?.focus();
        }}
        onConfirm={() => {
          setAsking(false);
          act(() => {
            cancel.mutate(task.taskId);
          });
        }}
      />
    </div>
  );
}
