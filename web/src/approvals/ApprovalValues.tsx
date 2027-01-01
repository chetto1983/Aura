import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ApprovalFiles } from './ApprovalFiles';
import { cardFiles, fileGroups } from './approvalFiles';
import { approvalPairs, approvalQuestion, shownPairs } from './approvalQuestion';
import { ScheduledConsentCard } from './ScheduledConsentCard';
import { parseScheduledConsent } from './scheduledConsent';
import type { Approval } from './useApprovals';
import { Label } from '@/components/ui/label';
import { cn } from '@/lib/utils';

interface ApprovalValuesProps {
  readonly approval: Approval;
  /** The field drawn in place of a value, by its name; none for one that stays as it is. */
  readonly field?: (
    name: string,
  ) => { readonly id: string; readonly control: ReactNode } | undefined;
  /** False once it was decided: the pictures of its files are no longer served. */
  readonly waiting?: boolean;
}

/**
 * What an approval asks to approve. A tool's call shows every value whole, beside its name or,
 * with line breaks, under it, and the thread scrolls: a box of their own hid lines and the
 * recipient behind a second scrollbar. The files it sends follow them. A call whose target stands for
 * its only value is its tail. An agent_job's consent reads as its own card; any other approval, and a
 * card whose params do not parse, is its text.
 */
export function ApprovalValues({ approval, field, waiting = true }: ApprovalValuesProps) {
  const { t, i18n } = useTranslation();
  const consent = parseScheduledConsent(approval.presentation);
  if (consent !== null) return <ScheduledConsentCard consent={consent} />;
  const parts = approvalPairs(approval, t);
  if (parts === null) {
    return (
      <p className="text-sm leading-relaxed whitespace-pre-wrap wrap-anywhere text-text-muted select-text">
        {approvalQuestion(approval, t)}
      </p>
    );
  }
  const { tail } = parts;
  const files = (approval.presentation && cardFiles(approval.presentation)) ?? [];
  const groups = fileGroups(files, t);
  const shown = shownPairs(approval, parts.pairs, t, i18n.language);
  const pairs = parts.pairs.map((pair, i) => ({
    ...(shown[i] ?? pair),
    field: field?.(pair.name),
    // While they are written in, the fields themselves say which values change.
    edited: field === undefined && approval.message?.edited?.includes(pair.name) === true,
  }));
  const mark = (
    <span className="ms-2 text-xs text-accent-text select-none">{t('approval.edit.edited')}</span>
  );
  const stacked = (index: number) =>
    pairs[index]?.field !== undefined || pairs[index]?.value.includes('\n') === true;
  return (
    <div className="flex flex-col gap-1.5 text-[0.8125rem] leading-snug">
      {pairs.length + groups.length === 0 ? null : (
        <dl
          data-testid="approval-args"
          className="grid grid-cols-[fit-content(40%)_minmax(0,1fr)] gap-x-3 gap-y-1 rounded-lg bg-bg/50 px-3 py-2 select-text"
        >
          {pairs.map(({ name, value, field: written, edited }, index) => (
            <div
              // By position: the arguments never reorder, and a call may repeat a name.
              key={index}
              className={cn(
                'col-span-2',
                !stacked(index) && name !== '' && 'grid grid-cols-subgrid',
                // A rule on both sides of a value with lines: where it ends must be plain to see.
                index > 0 &&
                  (stacked(index) || stacked(index - 1)) &&
                  'mt-0.5 border-t border-border pt-1.5',
              )}
            >
              {name === '' ? null : (
                <dt className="wrap-anywhere text-text-muted">
                  {written === undefined ? (
                    name
                  ) : (
                    <Label
                      htmlFor={written.id}
                      className="pb-1 text-[0.8125rem] font-normal text-text-muted"
                    >
                      {name}
                    </Label>
                  )}
                  {edited && stacked(index) ? mark : null}
                </dt>
              )}
              <dd className="whitespace-pre-wrap wrap-anywhere">
                {written?.control ?? value}
                {edited && !stacked(index) ? mark : null}
              </dd>
            </div>
          ))}
          {groups.map((group, index) => (
            <div
              key={`files-${String(index)}`}
              className={cn(
                'col-span-2',
                pairs.length + index > 0 && 'mt-0.5 border-t border-border pt-1.5',
              )}
            >
              <dt className="pb-1 wrap-anywhere text-text-muted">{group.label}</dt>
              <dd>
                <ApprovalFiles
                  token={approval.token}
                  files={group.files}
                  pictures={waiting}
                  alone={files.length === 1}
                />
              </dd>
            </div>
          ))}
        </dl>
      )}
      {tail === '' ? null : (
        <p className="px-3 whitespace-pre-wrap wrap-anywhere text-text-muted">{tail}</p>
      )}
    </div>
  );
}
