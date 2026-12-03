import { useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { Check, CirclePlay, Pause, Pencil, Play, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';
import { Spinner } from '../components/Spinner';
import { BoardLayout } from './BoardLayout';
import { BoardStateView, boardStatus } from './governanceView';
import { TaskRunHistory } from './TaskRunHistory';
import { SchedulerEditDialog } from './SchedulerEditDialog';
import { payloadText } from './schedulerPayload';
import {
  SCHEDULER_QUERY_KEY,
  useApproveTask,
  useCancelTask,
  usePauseTask,
  useResumeTask,
  useRunTask,
} from './useSchedulerMutations';
import { fetchSchedulerTasks, type SchedulerTask } from './governanceApi';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

// SchedulerBoard (GOV-03) is the mission-control scheduler: a dense, monospace task strip
// where each row is a channel — a status LED (green=active, amber pulsing=awaiting approval,
// steady amber=paused), the kind, the schedule + next fire as first-class monospace literals,
// and the operator verbs (approve / run / pause / resume / edit / delete) as a compact 44px icon
// rail on the trailing edge — a
// dense-list pattern that keeps the body wide enough for the schedule literal to stay readable
// in the ~300px master panel. The server leaves system-seeded sweeps out of the list and marks
// the database backup non-cancellable, so its row has no Delete and no Pause. Selecting a row opens its run
// history. The signature is the LED status
// system + the tabular next-fire; everything else stays quiet.

// scheduleText renders the schedule as a monospace literal: the cron string, the every-N
// interval, or the one-shot instant — falling back to a dash for an unschedulable row.
// eslint-disable-next-line react-refresh/only-export-components
export function scheduleText(task: SchedulerTask, dash: string): string {
  if (task.CronExpr !== '') return task.CronExpr;
  if (task.EveryMinutes > 0) return `every ${String(task.EveryMinutes)}m`;
  if (task.RunAt !== '' && !task.RunAt.startsWith('0001-01-01')) return task.RunAt;
  return dash;
}

// formatFire trims the RFC-3339 next-fire to a compact "YYYY-MM-DD HH:MM:SSZ" and guards the
// zero-time (0001-…) an unschedulable task carries — the raw value the old board leaked.
function formatFire(raw: string, dash: string): string {
  if (raw === '' || raw.startsWith('0001')) return dash;
  const m = /^(\d{4}-\d{2}-\d{2})T(\d{2}:\d{2}:\d{2})/.exec(raw);
  const date = m?.[1];
  const time = m?.[2];
  return date !== undefined && time !== undefined ? `${date} ${time}Z` : raw;
}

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
  return task.Cancellable && task.Status === 'paused' && task.PausedReason !== 'consent';
}

// kindLabel gives the mail watch's two kinds a readable name, because nobody typed them. Every
// other kind stays the word it has always shown.
function kindLabel(kind: string, t: TFunction): string {
  if (kind === 'pim_watch' || kind === 'pim_digest') {
    return t(`governance.scheduler.kind.${kind}`);
  }
  return kind;
}

export function SchedulerBoard() {
  const { t } = useTranslation();
  const [selected, setSelected] = useState<string | undefined>(undefined);
  const [editing, setEditing] = useState<SchedulerTask | null>(null);
  const [pendingDelete, setPendingDelete] = useState<SchedulerTask | null>(null);
  const restoreFocusRef = useRef<HTMLElement | null>(null);
  const dash = t('governance.scheduler.field.none');

  const approve = useApproveTask();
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
          return (
            <li
              key={task.ID}
              className={`group grid grid-cols-[auto_1fr_auto] items-center gap-3 border-b border-border/60 px-3 py-2 transition-colors ${
                isSelected ? 'bg-surface-3' : 'hover:bg-surface-2'
              }`}
            >
              {/* Status LED rail */}
              <span
                aria-hidden
                className={`h-2.5 w-2.5 shrink-0 rounded-full ${ledClass(task.Status)}`}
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
                <span className="flex min-w-0 max-w-full items-center gap-2">
                  <span className="truncate text-[15px] font-semibold text-text">
                    {kindLabel(task.Kind, t)}
                  </span>
                  <span
                    className={`rounded-sm border px-1.5 py-px font-mono text-[10px] uppercase tracking-wider ${chipClass(task.Status)}`}
                  >
                    {statusLabel(task, t)}
                  </span>
                </span>
                {/* The sentence the operator dictated, on the row itself. Without it the list
                    said only "reminder" and the text was unreadable until the task fired —
                    reported 2026-09-07. Rendered only when the payload carries one, so a
                    backup, which carries none, shows nothing rather than a blob. */}
                {payloadText(task.Payload) !== '' && (
                  <span className="line-clamp-1 w-full break-words text-[13px] text-text-muted">
                    {payloadText(task.Payload)}
                  </span>
                )}
                {/* One truncation context, schedule literal first: the cron/interval/one-shot
                    is the row's identity and always renders; the secondary next-fire ellipsizes
                    when the panel is narrow, so neither can collapse to a zero-width span. */}
                <span className="block w-full truncate font-mono text-[12px] text-text-muted">
                  <span>{scheduleText(task, dash)}</span>
                  <span aria-hidden className="px-1 text-text-disabled">
                    ·
                  </span>
                  <span className="tabular-nums text-text-faint">
                    {formatFire(task.NextRunAt, dash)}
                  </span>
                </span>
              </button>

              {/* Operator verbs — a compact, always-visible 44px icon rail (WCAG 2.5.8 target
                  size) on the trailing edge. Icon-only + aria-label keeps each verb keyboard/
                  screen-reader usable while leaving the body wide enough that the schedule literal
                  is never squeezed to a zero-width span; the destructive Delete is last and
                  confirm-gated. An always-visible rail (not a hover-reveal) avoids the reflow that
                  makes a row's own click target move out from under a tap on a touch viewport. */}
              <div className="flex items-center gap-0.5 justify-self-end">
                {task.Status === 'pending_approval' && (
                  <Button
                    type="button"
                    size="icon"
                    variant="default"
                    aria-label={
                      approve.isPending
                        ? t('governance.scheduler.actions.approving')
                        : t('governance.scheduler.actions.approve')
                    }
                    disabled={approve.isPending}
                    onClick={() => {
                      approve.mutate(task.ID);
                    }}
                  >
                    {approve.isPending ? (
                      <Spinner />
                    ) : (
                      <Check data-icon aria-hidden="true" className="size-4" />
                    )}
                  </Button>
                )}
                {task.Status === 'active' && (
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
                {task.Cancellable && task.Status === 'active' && (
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
                {task.Cancellable && (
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
                )}
              </div>
            </li>
          );
        })}
      </ul>
    </div>
  );

  return (
    <>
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
          kind: kindLabel(pendingDelete?.Kind ?? '', t),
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
