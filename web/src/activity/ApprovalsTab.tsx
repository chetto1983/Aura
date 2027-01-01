import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';
import { useCapabilities } from '../admin/useAdmin';
import {
  inertGrantsNotice,
  useApprovalGrants,
  useRevokeApprovalGrant,
  type ApprovalGrant,
} from '../approvals/useApprovalGrants';
import { formatSize } from '../chat/artifacts/artifactMeta';
import type { ActivityRow, ActivitySnapshot } from './activityApi';
import { DaySection, Entry, Section, SnapshotStatus } from './ActivityParts';
import { PendingSection } from './PendingSection';
import {
  approvalLine,
  grantLine,
  grantName,
  grantTitle,
  rowTitle,
  rowTone,
  timeOf,
  TONE_LED,
} from './activityWords';
import { conversationOf, usePendingDecisions } from './usePendingDecisions';
import { Button } from '@/components/ui/button';

// What waits for the person, the standing grants, each revocable here, and the cards the person
// decided today and yesterday, titled in the tool's own words. A desktop's Approvazioni tab shows
// the three together; a phone's panel has the activity between the first two.

function sinceOf(at: string, language: string, timeZone: string | undefined): string {
  return new Intl.DateTimeFormat(language, {
    day: 'numeric',
    month: 'short',
    year: 'numeric',
    ...(timeZone === undefined ? {} : { timeZone }),
  }).format(new Date(at));
}

/**
 * What a decided card showed, its target, its arguments and its files, then a line for each count its length
 * limit cut, in the card's own words (approvalQuestion.ts); the brief when the card kept neither.
 */
function detailsOf(row: ActivityRow, t: TFunction, language: string): string {
  const files = (row.files ?? []).map(
    ({ name, size }) => `${t('approval.files.label')}: ${name}, ${formatSize(size, t, language)}`,
  );
  if ((row.details ?? '') === '' && files.length === 0) {
    return row.brief ?? '';
  }
  return [
    row.details,
    ...files,
    row.omittedChars ? t('approval.question.omitted', { count: row.omittedChars }) : '',
    row.omittedArgs ? t('approval.question.omittedArgs', { count: row.omittedArgs }) : '',
  ]
    .filter(Boolean)
    .join('\n');
}

/**
 * A decided card: its words, linked to its chat, and on expand what the card showed (detailsOf).
 */
function ApprovalEntry({
  row,
  held,
  timeZone,
  language,
}: {
  readonly row: ActivityRow;
  /** Another card of its conversation still waits. */
  readonly held: boolean;
  readonly timeZone: string;
  readonly language: string;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const detailsId = useId();
  const details = detailsOf(row, t, language);
  return (
    <Entry
      led={TONE_LED[rowTone(row)]}
      title={rowTitle(row, t)}
      meta={timeOf(row.at, timeZone, language)}
      line={approvalLine(row, t, held)}
      {...(row.conversationId === undefined ? {} : { conversationId: row.conversationId })}
    >
      {details === '' ? null : (
        <>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-expanded={open}
            aria-controls={detailsId}
            onClick={() => {
              setOpen((was) => !was);
            }}
            className="h-auto px-0 py-0.5 text-[13px] text-text-muted hover:text-text"
          >
            {open ? t('activity.hideDetails') : t('activity.details')}
          </Button>
          {open ? (
            <p
              id={detailsId}
              className="whitespace-pre-wrap break-words font-mono text-[12px] text-text-muted"
            >
              {details}
            </p>
          ) : null}
        </>
      )}
    </Entry>
  );
}

function GrantEntry({
  grant,
  name,
  since,
  disabled,
  onRevoke,
}: {
  readonly grant: ApprovalGrant;
  readonly name: string;
  readonly since: string;
  readonly disabled: boolean;
  readonly onRevoke: () => void;
}) {
  const { t } = useTranslation();
  return (
    <li className="flex items-center justify-between gap-2 py-1.5">
      <div className="min-w-0">
        <p className="break-words text-[14px] font-medium text-text">{grantTitle(grant)}</p>
        <p className="break-words text-[13px] text-text-muted">{grantLine(grant, since, t)}</p>
      </div>
      <Button
        type="button"
        variant="outline"
        size="sm"
        aria-label={t('activity.revokeAria', { name })}
        disabled={disabled}
        onClick={onRevoke}
        className="shrink-0 text-[0.8125rem]"
      >
        {t('activity.revoke')}
      </Button>
    </li>
  );
}

/**
 * The standing grants, with the profile's notice when the gateway does not apply them; absent
 * when there are none and the read did not fail.
 */
export function GrantsSection({ timeZone }: { readonly timeZone: string | undefined }) {
  const { t, i18n } = useTranslation();
  const grantsQuery = useApprovalGrants();
  const revoke = useRevokeApprovalGrant();
  const notice = inertGrantsNotice(useCapabilities());
  const grants = grantsQuery.data ?? [];
  if (grants.length === 0 && !grantsQuery.isError) return null;
  return (
    <Section heading={t('activity.grants')}>
      {notice === undefined ? null : (
        <p role="status" className="pb-1 text-[13px] text-warning">
          {t(notice)}
        </p>
      )}
      {grantsQuery.isError ? (
        <p role="alert" className="pb-1 text-[13px] text-danger">
          {t('activity.grantsError')}
        </p>
      ) : null}
      {revoke.isError ? (
        <p role="alert" className="pb-1 text-[13px] text-danger">
          {t('settings.standingApprovals.revokeError')}
        </p>
      ) : null}
      <ul>
        {grants.map((grant) => (
          <GrantEntry
            key={`${grant.tool} ${grant.action}`}
            grant={grant}
            name={grantName(grant, grants)}
            since={sinceOf(grant.granted_at, i18n.language, timeZone)}
            disabled={revoke.isPending}
            onRevoke={() => {
              revoke.mutate({ tool: grant.tool, action: grant.action });
            }}
          />
        ))}
      </ul>
    </Section>
  );
}

/** The cards decided today, and yesterday's folded; `label` heads them where runs have the same days. */
export function DecidedDays({
  data,
  label,
}: {
  readonly data: ActivitySnapshot;
  readonly label?: string;
}) {
  const { t, i18n } = useTranslation();
  const waiting = new Set(
    usePendingDecisions().items.flatMap((item) =>
      item.kind === 'follow' ? [] : [conversationOf(item)],
    ),
  );
  const renderRow = (row: ActivityRow) => (
    <ApprovalEntry
      key={row.id}
      row={row}
      held={row.conversationId !== undefined && waiting.has(row.conversationId)}
      timeZone={data.timeZone}
      language={i18n.language}
    />
  );
  const heading = (day: string) => (label === undefined ? day : `${label} · ${day}`);
  return (
    <>
      <DaySection
        heading={heading(t('activity.today'))}
        rows={data.days[0]?.approvals ?? []}
        omitted={data.days[0]?.approvalsOmitted ?? 0}
        renderRow={renderRow}
      />
      <DaySection
        heading={heading(t('activity.yesterday'))}
        rows={data.days[1]?.approvals ?? []}
        omitted={data.days[1]?.approvalsOmitted ?? 0}
        folded
        renderRow={renderRow}
      />
    </>
  );
}

export function ApprovalsTab({
  data,
  isError,
}: {
  readonly data: ActivitySnapshot | undefined;
  readonly isError: boolean;
}) {
  return (
    <>
      <PendingSection />
      <GrantsSection timeZone={data?.timeZone} />
      {data === undefined ? <SnapshotStatus isError={isError} /> : <DecidedDays data={data} />}
    </>
  );
}
