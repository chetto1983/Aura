import { useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { CirclePlay, Pause, Pencil, Play, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';
import { Spinner } from '../components/Spinner';
import { BoardLayout } from './BoardLayout';
import { BoardStateView, boardStatus } from './governanceView';
import { MemoryTidyRow } from './MemoryTidyRow';
import { TaskRunHistory } from './TaskRunHistory';
import { SchedulerEditDialog } from './SchedulerEditDialog';
import { readSchedule } from './scheduleForm';
import { payloadText, payloadTitle } from './schedulerPayload';
import { kindLabel, runWords, scheduleWords } from './scheduleWords';
import {
  SCHEDULER_QUERY_KEY,
  useCancelTask,
  usePauseTask,
  useResumeTask,
  useRunTask,
} from './useSchedulerMutations';
import { fetchSchedulerTasks, type SchedulerTask } from './governanceApi';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

// SchedulerBoard (GOV-03) lists what the operator scheduled. Each row has a status LED
// (green=active, amber pulsing=awaiting approval, steady amber=paused), the task's name, what it
// does, and when it runs, in words and on the task's own clock, with the operator verbs (run /
// pause / resume / edit / delete) underneath. The server leaves the system's own tasks out, the
// backups included; the one a person decides on, the memory tidy, is a switch under the list, and
// under the empty state too. Selecting a row opens its run history.

// ledClass + chipClass map a status to its control-panel color: active is a steady green,
// awaiting-approval an amber that pulses for attention, paused a steady amber, anything else a
// muted dot.
function ledClass(status: string): string {
  if (status === 'active') return 'bg-success';
  if (status === 'pending_approval') return 'bg-warning animate-pulse';
  if (status === 'paused') return 'bg-warning';
  return 'bg-text-muted';
}

function chipClass(status: string): string {
  if (status === 'active') return 'text-success border-success/40';
  if (status === 'pending_approval' || status === 'paused') return 'text-warning border-warning/40';
  return 'text-text-muted border-border';
}

// statusLabel names the row's state; a task the scheduler paused says how many failed runs
// stopped it, so the operator knows to look at the run history before resuming.
function statusLabel(task: SchedulerTask, t: TFunction): string {
  if (task.Status === 'pending_approval') return t('governance.scheduler.awaiting');
  if (task.Status === 'active') return t('governance.scheduler.active');
  if (task.Status !== 'paused') return task.Status;
  if (task.PausedReason === 'failures') {
    return t('governance.scheduler.pausedAfterFailures', { count: task.ConsecutiveFailures });
  }
  if (task.PausedReason === 'identity_deactivated') {
    return t('governance.scheduler.pausedIdentityDeactivated');
  }
  if (task.PausedReason === 'consent') {
    return t('governance.scheduler.pausedForConsent');
  }
  return t('governance.scheduler.paused');
}

// A task paused for its consent comes back only through a new schedule from chat: the server
// refuses its resume (409), so the board does not offer one.
function resumable(task: SchedulerTask): boolean {
  return task.Status === 'paused' && task.PausedReason !== 'consent';
}

// taskName is the name the agent or the operator gave the task; one without a name says its kind.
// A mail watch's text is its kind and the account it reads, so there the text is the fuller name.
function taskName(task: SchedulerTask, t: TFunction): string {
  const kind = kindLabel(task.Kind, t);
  const text = payloadText(task.Kind, task.Payload);
  return payloadTitle(task.Payload) || (text.startsWith(kind) ? text : kind);
}

// A paused task has no next run: the stored one is where it stopped.
function nextRunText(task: SchedulerTask, language: string, t: TFunction): string {
  const when = task.Status === 'paused' ? '' : runWords(task.NextRunAt, task.TZ, language);
  return when === '' ? '' : ` · ${t('governance.scheduler.next', { when })}`;
}

// A message goes out as it was reviewed or not at all: the server refuses to run, pause or edit
// one (409), so its row offers only Delete.
function changeable(task: SchedulerTask): boolean {
  return task.Kind !== 'message';
}

export function SchedulerBoard() {
  const { t, i18n } = useTranslation();
  const [selected, setSelected] = useState<string | undefined>(undefined);
  const [editing, setEditing] = useState<SchedulerTask | null>(null);
  const [pendingDelete, setPendingDelete] = useState<SchedulerTask | null>(null);
  const restoreFocusRef = useRef<HTMLElement | null>(null);

  const run = useRunTask();
  const pause = usePauseTask();
  const resume = useResumeTask();
  const cancel = useCancelTask();

  const tasks = useQuery({
    queryKey: SCHEDULER_QUERY_KEY,
    queryFn: fetchSchedulerTasks,
    retry: false,
    // A board left open in its own tab hears nothing: the cockpit is one route whose surfaces
    // are mutually exclusive, so a run streams to the tab holding the conversation and never to
    // this one. Without this the board would stay frozen on whatever it fetched when it mounted
    // — measured 2026-09-07, a reminder created in chat was in Postgres, fired, delivered on
    // Telegram, and the board beside it never learned. The app-wide default in queryClient.ts
    // stays false: this widens ONE query, not the SPA's policy.
    refetchOnWindowFocus: true,
  });

  const rows: readonly SchedulerTask[] = tasks.data ?? [];
  const status = boardStatus({
    isLoading: tasks.isLoading,
    isError: tasks.isError,
    error: tasks.error,
    isEmpty: rows.length === 0,
  });
  const selectedTask = rows.find((task) => task.ID === selected);

  function selectRow(id: string, el: HTMLElement | null) {
    restoreFocusRef.current = el;
    setSelected(id);
  }

  const master = (
    <div className="flex flex-col">
      <header className="flex items-center justify-between border-b border-border px-3 py-2">
        <span className="font-mono text-[13px] font-semibold uppercase tracking-[0.18em] text-text">
          {t('governance.sections.scheduler')}
        </span>
        <span className="font-mono text-[12px] tabular-nums text-text-faint">
          {t('governance.scheduler.countLabel', { count: rows.length })}
        </span>
      </header>

      <ul aria-label={t('governance.sections.scheduler')} className="flex flex-col">
        {rows.map((task) => {
          const isSelected = selected === task.ID;
          const name = taskName(task, t);
          const text = payloadText(task.Kind, task.Payload);
          return (
            <li
              key={task.ID}
              className={`grid grid-cols-[auto_1fr] gap-x-3 border-b border-border/60 px-3 pt-3 pb-1 transition-colors ${
                isSelected ? 'bg-surface-3' : 'hover:bg-surface-2'
              }`}
            >
              {/* Status LED rail */}
              <span
                aria-hidden
                className={`mt-1.5 h-2.5 w-2.5 shrink-0 rounded-full ${ledClass(task.Status)}`}
              />

              {/* Selectable channel body → opens the run history */}
              <button
                type="button"
                aria-pressed={isSelected}
                onClick={(e) => {
                  selectRow(task.ID, e.currentTarget);
                }}
                className="flex min-w-0 flex-col items-start gap-0.5 text-left"
              >
                <span className="line-clamp-2 w-full break-words text-[15px] font-semibold text-text">
                  {name}
                </span>
                {/* The sentence the operator dictated, on the row itself: without it the text
                    was unreadable until the task fired (reported 2026-09-07). */}
                {text !== '' && text !== name && (
                  <span className="line-clamp-1 w-full break-words text-[13px] text-text-muted">
                    {text}
                  </span>
                )}
                <span className="w-full break-words text-[12px] tabular-nums text-text-muted">
                  {scheduleWords(readSchedule(task), i18n.language, t)}
                  <span className="text-text-faint">{nextRunText(task, i18n.language, t)}</span>
                </span>
              </button>

              {/* The state, then the operator verbs: an always-visible rail of 44px icons (WCAG
                  2.5.8 target size), Delete last and confirm-gated. They sit under the text,
                  because beside it they left the ~300px master panel no room for the name. */}
              <div className="col-start-2 flex items-center gap-0.5">
                <span
                  className={`mr-auto rounded-sm border px-1.5 py-px font-mono text-[10px] uppercase tracking-wider ${chipClass(task.Status)}`}
                >
                  {statusLabel(task, t)}
                </span>
                {changeable(task) && task.Status === 'active' && (
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    aria-label={
                      run.isPending
                        ? t('governance.scheduler.actions.running')
                        : t('governance.scheduler.actions.run')
                    }
                    disabled={run.isPending}
                    onClick={() => {
                      run.mutate(task.ID);
                    }}
                  >
                    {run.isPending ? (
                      <Spinner />
                    ) : (
                      <Play data-icon aria-hidden="true" className="size-4" />
                    )}
                  </Button>
                )}
                {changeable(task) && task.Status === 'active' && (
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    aria-label={
                      pause.isPending
                        ? t('governance.scheduler.actions.pausing')
                        : t('governance.scheduler.actions.pause')
                    }
                    disabled={pause.isPending}
                    onClick={() => {
                      pause.mutate(task.ID);
                    }}
                  >
                    {pause.isPending ? (
                      <Spinner />
                    ) : (
                      <Pause data-icon aria-hidden="true" className="size-4" />
                    )}
                  </Button>
                )}
                {resumable(task) && (
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    aria-label={
                      resume.isPending
                        ? t('governance.scheduler.actions.resuming')
                        : t('governance.scheduler.actions.resume')
                    }
                    disabled={resume.isPending}
                    onClick={() => {
                      resume.mutate(task.ID);
                    }}
                  >
                    {resume.isPending ? (
                      <Spinner />
                    ) : (
                      <CirclePlay data-icon aria-hidden="true" className="size-4" />
                    )}
                  </Button>
                )}
                {changeable(task) && (
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    aria-label={t('governance.scheduler.actions.edit')}
                    onClick={() => {
                      setEditing(task);
                    }}
                  >
                    <Pencil data-icon aria-hidden="true" className="size-4" />
                  </Button>
                )}
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  aria-label={t('governance.scheduler.actions.delete')}
                  className="text-danger hover:text-danger"
                  onClick={() => {
                    setPendingDelete(task);
                  }}
                >
                  <Trash2 data-icon aria-hidden="true" className="size-4" />
                </Button>
              </div>
            </li>
          );
        })}
      </ul>
      <MemoryTidyRow />
    </div>
  );

  return (
    <>
      <div className="flex h-full min-h-0 flex-col">
        <div className="min-h-0 flex-1">
          <BoardStateView
            status={status}
            emptyHeading={t('governance.scheduler.emptyHeading')}
            emptyBody={t('governance.scheduler.emptyBody')}
            onRetry={() => {
              void tasks.refetch();
            }}
          >
            <BoardLayout
              master={master}
              detail={
                selectedTask !== undefined ? (
                  <TaskRunHistory
                    task={selectedTask}
                    onClose={() => {
                      setSelected(undefined);
                    }}
                  />
                ) : undefined
              }
              detailOpen={selectedTask !== undefined}
              onCloseDetail={() => {
                setSelected(undefined);
              }}
              restoreFocusRef={restoreFocusRef}
              detailLabel={t('governance.detailEmpty')}
            />
          </BoardStateView>
        </div>
        {status === 'empty' ? (
          <div className="mx-auto w-full max-w-md">
            <MemoryTidyRow />
          </div>
        ) : null}
      </div>

      {editing !== null && (
        <SchedulerEditDialog
          task={editing}
          open
          onClose={() => {
            setEditing(null);
          }}
        />
      )}

      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(next) => {
          if (!next) setPendingDelete(null);
        }}
        title={t('governance.scheduler.delete.title')}
        description={t('governance.scheduler.delete.body', {
          name: pendingDelete === null ? '' : taskName(pendingDelete, t),
        })}
        cancelLabel={t('governance.scheduler.delete.cancel')}
        confirmLabel={t('governance.scheduler.delete.confirm')}
        confirmVariant="destructive"
        onConfirm={() => {
          const target = pendingDelete;
          setPendingDelete(null);
          if (target) cancel.mutate(target.ID);
        }}
      />
    </>
  );
}
