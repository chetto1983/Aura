import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../admin/useAdmin';
import { APPROVALS_PANEL_ATTRIBUTE } from '../chat/useApprovalFocus';
import type { SchedulerTask } from '../governance/schedulerApi';
import { runWords } from '../governance/scheduleWords';
import { ledClass } from '../governance/statusStyle';
import { taskName } from '../governance/taskName';
import type { ActivityRow, ActivitySnapshot } from './activityApi';
import { DaySection, Entry, Section, SnapshotStatus } from './ActivityParts';
import { rowLine, rowTitle, rowTone, timeOf, TONE_LED } from './activityWords';
import { ApprovalsTab, DecidedDays, GrantsSection } from './ApprovalsTab';
import { PanelHead } from './PanelHead';
import { PendingSection } from './PendingSection';
import { useOpenJob } from './jobSheetContext';
import { useOpenScheduledTask } from './scheduledTaskSheetContext';
import { openedFrom } from './scheduledTaskState';
import { useActivity } from './useActivity';
import { usePendingDecisions } from './usePendingDecisions';
import { WaitingSection } from './WaitingSection';
import { Button } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';

// The side panel's `activity` tenant, read from GET /api/activity, in two tabs: Attività, the mail
// conversations Aura waits on, what it will run next and what it ran on its own today and
// yesterday, the background jobs among them; Approvazioni, what waits for the person, the standing grants and the cards the person
// decided. A dot on Approvazioni says something waits. A phone's sheet has no tabs: what waits comes
// first, and the sheet scrolls through the rest.

// A phone's row that only links is one target: its link covers it, under what the row has of its
// own: its buttons, the line of actions (a disabled button lets a tap through) and the text a button
// opened. A row that opens on a card has no such cover: its opener is the target (PendingRow).
const TOUCH_ROWS = [
  '[&_[data-row]]:relative [&_[data-row]]:min-h-[2.875rem]',
  '[&_[data-row]_a]:after:absolute [&_[data-row]_a]:after:inset-0',
  '[&_[data-row]_[data-task-opener]]:static',
  '[&_[data-row]_[data-task-opener]]:after:absolute [&_[data-row]_[data-task-opener]]:after:inset-0',
  '[&_[data-row]_button]:relative [&_[data-row]_button]:z-10',
  '[&_[data-row]_button~p]:relative [&_[data-row]_button~p]:z-10',
  '[&_[data-row-actions]]:relative [&_[data-row-actions]]:z-10',
].join(' ');

// While a message is corrected the sheet's few lines go to it: the head scrolls with the list.
const WHILE_EDITING = '[&:has([data-message-editor])_header]:static';

type PanelTab = 'activity' | 'approvals';

function isPanelTab(value: string): value is PanelTab {
  return value === 'activity' || value === 'approvals';
}

function UpcomingEntry({
  task,
  language,
}: {
  readonly task: SchedulerTask;
  readonly language: string;
}) {
  const { t } = useTranslation();
  const open = useOpenScheduledTask();
  const opened = openedFrom(task);
  return (
    <Entry
      led={ledClass(task.Status)}
      title={taskName(task, t)}
      meta={runWords(task.NextRunAt, task.TZ, language)}
      line={task.Status === 'pending_approval' ? t('governance.scheduler.awaiting') : ''}
      {...(opened === undefined
        ? {}
        : {
            opens: {
              taskId: task.ID,
              onOpen: () => {
                open(opened);
              },
            },
          })}
    />
  );
}

function RowEntry({
  row,
  timeZone,
  language,
}: {
  readonly row: ActivityRow;
  readonly timeZone: string;
  readonly language: string;
}) {
  const { t } = useTranslation();
  const openJob = useOpenJob();
  return (
    <Entry
      led={TONE_LED[rowTone(row)]}
      title={rowTitle(row, t)}
      meta={timeOf(row.at, timeZone, language)}
      line={rowLine(row, t)}
      {...(row.kind === 'job'
        ? {
            opens: {
              taskId: row.id,
              onOpen: () => {
                openJob(row);
              },
            },
          }
        : row.conversationId === undefined
          ? {}
          : { conversationId: row.conversationId })}
    />
  );
}

/** The Attività tab: what Aura waits on, the next tasks, then the runs of today and yesterday. */
function RunsTab({
  data,
  language,
}: {
  readonly data: ActivitySnapshot;
  readonly language: string;
}) {
  const { t } = useTranslation();
  const renderRow = (row: ActivityRow) => (
    <RowEntry key={row.id} row={row} timeZone={data.timeZone} language={language} />
  );
  return (
    <>
      <WaitingSection timeZone={data.timeZone} />
      <Section heading={t('activity.upcoming')}>
        {data.upcoming.length === 0 ? (
          <p className="text-[13px] text-text-muted">{t('activity.empty')}</p>
        ) : (
          <ul>
            {data.upcoming.map((task) => (
              <UpcomingEntry key={task.ID} task={task} language={language} />
            ))}
          </ul>
        )}
      </Section>
      <DaySection
        heading={t('activity.today')}
        rows={data.days[0]?.rows ?? []}
        omitted={data.days[0]?.omitted ?? 0}
        renderRow={renderRow}
      />
      <DaySection
        heading={t('activity.yesterday')}
        rows={data.days[1]?.rows ?? []}
        omitted={data.days[1]?.omitted ?? 0}
        renderRow={renderRow}
      />
    </>
  );
}

function BoardLink({ onOpenBoard }: { readonly onOpenBoard: () => void }) {
  const { t } = useTranslation();
  // Strumenti is an admin surface: a member who followed the link would be sent back to the chat.
  const { isAdmin } = useCapabilities();
  return isAdmin ? (
    <footer className="shrink-0 border-t border-border px-4 py-2">
      <Button type="button" variant="ghost" onClick={onOpenBoard} className="px-0 text-[13px]">
        {t('activity.openBoard')}
      </Button>
    </footer>
  ) : null;
}

export function ActivityPanel({
  onClose,
  onOpenBoard,
  phone,
}: {
  readonly onClose: () => void;
  /** Opens Strumenti on the scheduled tasks, where every task and its history are. */
  readonly onOpenBoard: () => void;
  /** Below the phone breakpoint: one list, with no tabs. */
  readonly phone?: boolean | undefined;
}) {
  const { t, i18n } = useTranslation();
  const { data, isError } = useActivity();
  const pending = usePendingDecisions();
  const [tab, setTab] = useState<PanelTab>('activity');
  const runs =
    data === undefined ? (
      <SnapshotStatus isError={isError} />
    ) : (
      <RunsTab data={data} language={i18n.language} />
    );
  if (phone === true) {
    return (
      // Marked as the desktop's panel is: the thread under the sheet leaves the focus here. It
      // takes it itself once the last row is answered, since the row that had it is gone.
      <div
        {...{ [APPROVALS_PANEL_ATTRIBUTE]: '' }}
        tabIndex={-1}
        className={`flex min-h-full flex-col outline-none ${TOUCH_ROWS} ${WHILE_EDITING}`}
      >
        <PanelHead onClose={onClose} phone />
        <div className="divide-y divide-border">
          <PendingSection />
          {runs}
          <GrantsSection timeZone={data?.timeZone} />
          {data === undefined ? null : (
            <DecidedDays data={data} label={t('activity.tabs.approvals')} />
          )}
        </div>
        <BoardLink onOpenBoard={onOpenBoard} />
      </div>
    );
  }
  return (
    <div
      {...{ [APPROVALS_PANEL_ATTRIBUTE]: '' }}
      tabIndex={-1}
      className="flex h-full min-h-0 flex-col outline-none"
    >
      <PanelHead onClose={onClose} />
      <Tabs
        value={tab}
        onValueChange={(value) => {
          if (isPanelTab(value)) setTab(value);
        }}
        className="min-h-0 flex-1 gap-0"
      >
        <TabsList className="mx-4 my-2 w-auto">
          <TabsTrigger value="activity">{t('activity.tabs.activity')}</TabsTrigger>
          <TabsTrigger value="approvals">
            {t('activity.tabs.approvals')}
            {pending.count > 0 ? (
              <span
                role="img"
                aria-label={t('activity.pendingDot', { count: pending.count })}
                className="h-2 w-2 shrink-0 rounded-full bg-warning"
              />
            ) : null}
          </TabsTrigger>
        </TabsList>
        {/* A failed background refresh keeps the activity already shown. */}
        <TabsContent
          value="activity"
          className="min-h-0 divide-y divide-border overflow-y-auto border-t border-border"
        >
          {runs}
        </TabsContent>
        <TabsContent
          value="approvals"
          className="min-h-0 divide-y divide-border overflow-y-auto border-t border-border"
        >
          <ApprovalsTab data={data} isError={isError} />
        </TabsContent>
      </Tabs>
      <BoardLink onOpenBoard={onOpenBoard} />
    </div>
  );
}
