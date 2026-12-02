import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { CalendarClock, Check, TriangleAlert } from 'lucide-react';
import type { ConsentSubject, ScheduledConsent } from './scheduledConsent';
import { cadenceText } from './cadence';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { WarningNote } from '@/components/WarningNote';
import { cn } from '@/lib/utils';

// ScheduledConsentCard is the body of an agent_job's approval card: what the task does, when,
// and each tool its runs may use, marked as the chat trial ran it or not, with whom and where it
// reaches (spec 2026-12-01). It follows MessageDraftCard's layout; the approval's buttons stay
// InlineApprovalCard's.

/** A goal longer than this starts clamped to a few lines, with a control to read it whole. */
const GOAL_CLAMP_CHARS = 180;

export interface ScheduledConsentCardProps {
  readonly consent: ScheduledConsent;
}

export function ScheduledConsentCard({ consent }: ScheduledConsentCardProps) {
  const { t, i18n } = useTranslation();
  const goalId = useId();
  const [expanded, setExpanded] = useState(false);
  const long = consent.goal.length > GOAL_CLAMP_CHARS;
  const title = t('approval.question.scheduledConsent.title');
  const cadence = cadenceText(consent.schedule, i18n.language, t);

  return (
    <section
      aria-label={title}
      className="rounded-xl border border-border bg-card px-4 py-3 text-card-foreground shadow-sm"
    >
      <header className="mb-3 flex items-center gap-2 text-sm font-semibold">
        <CalendarClock aria-hidden="true" className="size-4 text-text-muted" />
        <span>{title}</span>
      </header>

      <div className="space-y-3">
        <div className="space-y-1">
          <p className="text-xs text-text-muted">{t('approval.question.scheduledConsent.goal')}</p>
          <p
            id={goalId}
            className={cn(
              'whitespace-pre-wrap text-sm wrap-anywhere text-text',
              long && !expanded && 'line-clamp-3',
            )}
          >
            {consent.goal}
          </p>
          {long ? (
            <Button
              type="button"
              variant="ghost"
              aria-expanded={expanded}
              aria-controls={goalId}
              onClick={() => {
                setExpanded((open) => !open);
              }}
              // The variant's 44px floor and 13px semibold would outsize the xs labels around it.
              className="h-auto min-h-0 px-0 py-0.5 text-xs font-normal text-text-muted hover:bg-transparent hover:text-text hover:underline"
            >
              {t(
                expanded
                  ? 'approval.question.scheduledConsent.showLess'
                  : 'approval.question.scheduledConsent.showMore',
              )}
            </Button>
          ) : null}
        </div>

        <dl className="grid grid-cols-2 gap-3 text-sm">
          <div className="space-y-1">
            <dt className="text-xs text-text-muted">
              {t('approval.question.scheduledConsent.schedule')}
            </dt>
            <dd className="font-medium wrap-anywhere">
              {cadence.text}
              {cadence.expr ? (
                <span className="mt-0.5 block font-mono text-xs font-normal text-text-muted">
                  {cadence.expr}
                </span>
              ) : null}
            </dd>
          </div>
          <div className="space-y-1">
            <dt className="text-xs text-text-muted">
              {t('approval.question.scheduledConsent.when')}
            </dt>
            <dd className="font-medium wrap-anywhere">{consent.when}</dd>
          </div>
        </dl>

        <div className="space-y-1">
          <p className="text-xs text-text-muted">{t('approval.question.scheduledConsent.tools')}</p>
          <ul className="divide-y divide-border rounded-lg border border-border">
            {consent.subjects.map((subject) => (
              <SubjectRow key={subject.label} subject={subject} />
            ))}
          </ul>
        </div>

        {consent.open.length > 0 ? (
          <WarningNote>
            {t('approval.question.scheduledConsent.openEgress', {
              tools: consent.open.join(', '),
            })}
          </WarningNote>
        ) : null}
      </div>
    </section>
  );
}

function SubjectRow({ subject }: { readonly subject: ConsentSubject }) {
  const { t } = useTranslation();
  return (
    <li className="flex flex-col gap-1.5 px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        {subject.tried ? (
          <Badge variant="success">
            <Check aria-hidden="true" />
            {t('approval.question.scheduledConsent.tried')}
          </Badge>
        ) : (
          <Badge variant="warning">
            <TriangleAlert aria-hidden="true" />
            {t('approval.question.scheduledConsent.untried')}
          </Badge>
        )}
        <span className="font-mono text-[0.8125rem] wrap-anywhere">{subject.label}</span>
      </div>
      <Bindings
        label={t('approval.question.scheduledConsent.recipients')}
        values={subject.recipients}
      />
      <Bindings label={t('approval.question.scheduledConsent.domains')} values={subject.domains} />
      {subject.anySite ? (
        <p className="text-xs text-text-muted">
          {t('approval.question.scheduledConsent.domains')}:{' '}
          <span className="font-medium text-text">
            {t('approval.question.scheduledConsent.anySite')}
          </span>
        </p>
      ) : null}
    </li>
  );
}

function Bindings({
  label,
  values,
}: {
  readonly label: string;
  readonly values: readonly string[];
}) {
  if (values.length === 0) return null;
  return (
    <div className="flex flex-wrap items-center gap-1 text-xs">
      <span className="text-text-muted">{label}:</span>
      {values.map((value) => (
        <span
          key={value}
          className="rounded-md border border-border bg-surface px-1.5 py-0.5 font-mono wrap-anywhere text-text"
        >
          {value}
        </span>
      ))}
    </div>
  );
}
