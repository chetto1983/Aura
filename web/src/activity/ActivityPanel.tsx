import type { ReactNode } from 'react';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { useCapabilities } from '../admin/useAdmin';
import { useApprovalGrants, useRevokeApprovalGrant } from '../approvals/useApprovalGrants';
import type { SchedulerTask } from '../governance/governanceApi';
import { runWords } from '../governance/scheduleWords';
import { requestGovernanceSection } from '../governance/sectionRequest';
import { ledClass } from '../governance/statusStyle';
import { taskName } from '../governance/taskName';
import type { ActivityDay, ActivityRow } from './activityApi';
import { rowLine, rowTitle, rowTone, type RowTone } from './activityWords';
import { useActivity } from './useActivity';
import { Button } from '@/components/ui/button';

// The side panel's `activity` tenant: what Aura will run next, what it did on its own and what the
// person decided today and yesterday, read from GET /api/activity, and the standing grants.

const TONE_LED: Readonly<Record<RowTone, string>> = {
  ok: 'bg-success',
  failed: 'bg-danger',
  attention: 'bg-warning',
  neutral: 'bg-text-muted',
};

function timeOf(at: string, timeZone: string, language: string): string {
  return new Intl.DateTimeFormat(language, {
    hour: '2-digit',
    minute: '2-digit',
    timeZone,
  }).format(new Date(at));
}

function Entry({
  led,
  title,
  meta,
  line,
  href,
}: {
  readonly led: string;
  readonly title: string;
  readonly meta: string;
  readonly line: string;
  readonly href?: string;
}) {
  return (
    <li className="flex items-start gap-2 py-1.5">
      <span aria-hidden="true" className={`mt-1.5 h-2 w-2 shrink-0 rounded-full ${led}`} />
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline justify-between gap-2">
          {href === undefined ? (
            <span className="min-w-0 break-words text-[14px] font-medium text-text">{title}</span>
          ) : (
            <Link
              to={href}
              className="min-w-0 break-words text-[14px] font-medium text-text underline-offset-2 hover:underline"
            >
              {title}
            </Link>
          )}
          <span className="shrink-0 font-mono text-[12px] tabular-nums text-text-muted">
            {meta}
          </span>
        </div>
        {line === '' ? null : <p className="break-words text-[13px] text-text-muted">{line}</p>}
      </div>
    </li>
  );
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
  return (
    <Entry
      led={TONE_LED[rowTone(row)]}
      title={rowTitle(row, t)}
      meta={timeOf(row.at, timeZone, language)}
      line={rowLine(row, t)}
      {...(row.conversationId === undefined
        ? {}
        : { href: `/c/${encodeURIComponent(row.conversationId)}` })}
    />
  );
}

function Section({
  heading,
  children,
}: {
  readonly heading: string;
  readonly children: ReactNode;
}) {
  return (
    <section className="px-4 py-3">
      <h3 className="mb-1 font-mono text-[11px] uppercase tracking-wider text-text-muted">
        {heading}
      </h3>
      {children}
    </section>
  );
}

function DaySection({
  heading,
  day,
  timeZone,
  language,
}: {
  readonly heading: string;
  readonly day: ActivityDay | undefined;
  readonly timeZone: string;
  readonly language: string;
}) {
  const { t } = useTranslation();
  const rows = day?.rows ?? [];
  return (
    <Section heading={heading}>
      {rows.length === 0 ? (
        <p className="text-[13px] text-text-muted">{t('activity.empty')}</p>
      ) : (
        <ul>
          {rows.map((row) => (
            <RowEntry key={row.id} row={row} timeZone={timeZone} language={language} />
          ))}
        </ul>
      )}
      {day !== undefined && day.omitted > 0 ? (
        <p className="pt-1 text-[13px] text-text-muted">
          {t('activity.more', { count: day.omitted })}
        </p>
      ) : null}
    </Section>
  );
}

/** The standing grants, each revocable here; the section is absent when there are none. */
function GrantsSection() {
  const { t } = useTranslation();
  const grants = useApprovalGrants().data ?? [];
  const revoke = useRevokeApprovalGrant();
  if (grants.length === 0) return null;
  return (
    <Section heading={t('activity.grants')}>
      {revoke.isError ? (
        <p role="alert" className="pb-1 text-[13px] text-danger">
          {t('settings.standingApprovals.revokeError')}
        </p>
      ) : null}
      <ul>
        {grants.map((grant) => (
          <li
            key={`${grant.tool} ${grant.action}`}
            className="flex items-center justify-between gap-2 py-1.5"
          >
            <span className="min-w-0 break-words text-[13px] text-text">
              {[grant.tool, grant.action, grant.subject].join(' · ')}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={revoke.isPending}
              onClick={() => {
                revoke.mutate({ tool: grant.tool, action: grant.action });
              }}
              className="shrink-0 text-[0.8125rem]"
            >
              {t('activity.revoke')}
            </Button>
          </li>
        ))}
      </ul>
    </Section>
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
  const { data, isError } = useActivity(true);
  // Governance is an admin surface: a member who followed the link would be sent back to the chat.
  const { isAdmin } = useCapabilities();
  const language = i18n.language;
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
      <div className="min-h-0 flex-1 divide-y divide-border overflow-y-auto">
        {/* A failed background refresh keeps the activity already shown. */}
        {data === undefined ? (
          isError ? (
            <p role="alert" className="p-4 text-[13px] text-danger">
              {t('activity.error')}
            </p>
          ) : (
            <p role="status" className="p-4 text-[13px] text-text-muted">
              {t('activity.loading')}
            </p>
          )
        ) : (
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
              day={data.days[0]}
              timeZone={data.timeZone}
              language={language}
            />
            <DaySection
              heading={t('activity.yesterday')}
              day={data.days[1]}
              timeZone={data.timeZone}
              language={language}
            />
          </>
        )}
        <GrantsSection />
      </div>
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
