import { useState } from 'react';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../admin/useAdmin';
import type { SchedulerTask } from '../governance/governanceApi';
import { runWords } from '../governance/scheduleWords';
import { requestGovernanceSection } from '../governance/sectionRequest';
import { ledClass } from '../governance/statusStyle';
import { taskName } from '../governance/taskName';
import type { ActivityRow, ActivitySnapshot } from './activityApi';
import { DaySection, Entry, Section, SnapshotStatus } from './ActivityParts';
import { rowLine, rowTitle, rowTone, timeOf, TONE_LED, type RowClock } from './activityWords';
import { ApprovalsTab } from './ApprovalsTab';
import { useActivity } from './useActivity';
import { usePendingDecisions } from './usePendingDecisions';
import { Button } from '@/components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';

// The side panel's `activity` tenant, read from GET /api/activity, in two tabs: Attività, what
// Aura will run next and what it ran on its own today and yesterday; Approvazioni, what waits for
// the person, the standing grants and the cards the person decided. A dot on Approvazioni says
// something waits.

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
  return (
    <Entry
      led={ledClass(task.Status)}
      title={taskName(task, t)}
      meta={runWords(task.NextRunAt, task.TZ, language)}
      line={task.Status === 'pending_approval' ? t('governance.scheduler.awaiting') : ''}
    />
  );
}

function RowEntry({ row, clock }: { readonly row: ActivityRow; readonly clock: RowClock }) {
  const { t } = useTranslation();
  return (
    <Entry
      led={TONE_LED[rowTone(row)]}
      title={rowTitle(row, t)}
      meta={timeOf(row.at, clock.timeZone, clock.language, clock.date)}
      line={rowLine(row, t, clock)}
      {...(row.conversationId === undefined
        ? {}
        : { href: `/c/${encodeURIComponent(row.conversationId)}` })}
    />
  );
}

/** The Attività tab: the next tasks, then the runs of today and yesterday. */
function RunsTab({
  data,
  language,
}: {
  readonly data: ActivitySnapshot;
  readonly language: string;
}) {
  const { t } = useTranslation();
  const renderRow = (date: string) => (row: ActivityRow) => (
    <RowEntry key={row.id} row={row} clock={{ timeZone: data.timeZone, language, date }} />
  );
  return (
    <>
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
        renderRow={renderRow(data.days[0]?.date ?? '')}
      />
      <DaySection
        heading={t('activity.yesterday')}
        rows={data.days[1]?.rows ?? []}
        omitted={data.days[1]?.omitted ?? 0}
        renderRow={renderRow(data.days[1]?.date ?? '')}
      />
    </>
  );
}

export function ActivityPanel({
  onClose,
  onOpenBoard,
}: {
  readonly onClose: () => void;
  /** Opens the governance surface, where the scheduler board holds every task and its history. */
  readonly onOpenBoard: () => void;
}) {
  const { t, i18n } = useTranslation();
  const { data, isError } = useActivity();
  const [tab, setTab] = useState<PanelTab>('activity');
  const pending = usePendingDecisions();
  // Governance is an admin surface: a member who followed the link would be sent back to the chat.
  const { isAdmin } = useCapabilities();
  return (
    <div className="flex h-full min-h-0 flex-col">
      <header className="flex shrink-0 items-center justify-between gap-2 border-b border-border px-4 py-2">
        <h2 className="font-display text-[18px] font-semibold text-text">{t('activity.title')}</h2>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          aria-label={t('activity.close')}
          onClick={onClose}
          className="text-text-muted hover:bg-surface-2 hover:text-text"
        >
          <X data-icon="icon" aria-hidden="true" focusable="false" />
        </Button>
      </header>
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
          {data === undefined ? (
            <SnapshotStatus isError={isError} />
          ) : (
            <RunsTab data={data} language={i18n.language} />
          )}
        </TabsContent>
        <TabsContent
          value="approvals"
          className="min-h-0 divide-y divide-border overflow-y-auto border-t border-border"
        >
          <ApprovalsTab data={data} isError={isError} />
        </TabsContent>
      </Tabs>
      {isAdmin ? (
        <footer className="shrink-0 border-t border-border px-4 py-2">
          <Button
            type="button"
            variant="ghost"
            onClick={() => {
              requestGovernanceSection('scheduler');
              onOpenBoard();
            }}
            className="px-0 text-[13px]"
          >
            {t('activity.openBoard')}
          </Button>
        </footer>
      ) : null}
    </div>
  );
}
