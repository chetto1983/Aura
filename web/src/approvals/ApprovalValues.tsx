import { useTranslation } from 'react-i18next';
import { argPairs } from './approvalArgs';
import { approvalQuestion, gatewayQuestionParts } from './approvalQuestion';
import { ScheduledConsentCard } from './ScheduledConsentCard';
import { parseScheduledConsent } from './scheduledConsent';
import type { Approval } from './useApprovals';
import { cn } from '@/lib/utils';

/**
 * What an approval asks to approve. A gateway call shows every value whole, beside its name or,
 * with line breaks, under it, and the thread scrolls: a box of their own hid lines and the
 * recipient behind a second scrollbar. An agent_job's consent reads as its own card; any other
 * approval, and a card whose params do not parse, is its text.
 */
export function ApprovalValues({ approval }: { readonly approval: Approval }) {
  const { t } = useTranslation();
  const consent = parseScheduledConsent(approval.presentation);
  if (consent !== null) return <ScheduledConsentCard consent={consent} />;
  const parts = gatewayQuestionParts(approval, t);
  if (parts === null) {
    return (
      <p className="text-sm leading-relaxed whitespace-pre-wrap wrap-anywhere text-text-muted select-text">
        {approvalQuestion(approval, t)}
      </p>
    );
  }
  const pairs = argPairs(parts.args);
  const hasLines = (index: number) => pairs[index]?.value.includes('\n') === true;
  return (
    <div className="flex flex-col gap-1.5 text-[0.8125rem] leading-snug">
      <dl
        data-testid="approval-args"
        className="grid grid-cols-[fit-content(40%)_minmax(0,1fr)] gap-x-3 gap-y-1 rounded-lg bg-bg/50 px-3 py-2 select-text"
      >
        {pairs.map(({ name, value }, index) => (
          <div
            // By position: the arguments never reorder, and a call may repeat a name.
            key={index}
            className={cn(
              'col-span-2',
              !hasLines(index) && name !== '' && 'grid grid-cols-subgrid',
              // A rule on both sides of a value with lines: where it ends must be plain to see.
              index > 0 &&
                (hasLines(index) || hasLines(index - 1)) &&
                'mt-0.5 border-t border-border pt-1.5',
            )}
          >
            {name === '' ? null : <dt className="wrap-anywhere text-text-muted">{name}</dt>}
            <dd className="whitespace-pre-wrap wrap-anywhere">{value}</dd>
          </div>
        ))}
      </dl>
      {parts.tail === '' ? null : (
        <p className="px-3 whitespace-pre-wrap wrap-anywhere text-text-muted">{parts.tail}</p>
      )}
    </div>
  );
}
