import { useId } from 'react';
import { Link } from 'react-router';
import { useTranslation } from 'react-i18next';
import { DocumentCard } from './DocumentCard';
import type { DocumentRow } from './documentsApi';
import type { LabelNames } from './documentsModel';
import { useMoved } from './movedAway';
import { useCapabilities } from '@/admin/useAdmin';

/** On a phone the strip is rows, and more than these would push the list off the screen. */
const PHONE_ROWS = 3;

/** The newest papers to check, over the list. It is not there when nothing waits. */
export function ToCheckStrip({
  waiting,
  names,
  phone,
  onOpen,
}: {
  readonly waiting: { readonly rows: readonly DocumentRow[]; readonly total: number } | undefined;
  readonly names: LabelNames;
  readonly phone: boolean;
  readonly onOpen: (id: string) => void;
}) {
  const { t } = useTranslation();
  const heading = useId();
  const moved = useMoved(useCapabilities().identityId);
  // The strip holds what it showed while the person is on it: a moved paper leaves it at once.
  const rows = waiting?.rows.filter((row) => !moved.has(row.source_key)) ?? [];
  const total = (waiting?.total ?? 0) - ((waiting?.rows.length ?? 0) - rows.length);
  if (!waiting || total === 0) return null;
  return (
    <section aria-labelledby={heading} className="shrink-0 px-3 pt-2 pb-3">
      <div className="flex items-center gap-2 pb-1">
        <h2 id={heading} className="font-display text-xl font-semibold">
          {t('documents.workspace.inbox')}
        </h2>
        <span className="rounded-full bg-warning/15 px-2 py-0.5 text-xs font-semibold text-warning tabular-nums">
          {total}
        </span>
        <Link
          to="/documents/inbox"
          className="ml-auto inline-flex min-h-[44px] items-center rounded-lg px-2 text-sm font-semibold text-info md:min-h-8"
        >
          {t('documents.workspace.checkThem')}
        </Link>
      </div>
      <ul
        className={
          phone
            ? 'flex flex-col gap-2'
            : // One line, each as wide as a column of the list; the rest scrolls sideways.
              '-m-1 grid auto-cols-[max(11rem,calc((100%-4.375rem)/6))] grid-flow-col gap-3.5 overflow-x-auto p-1'
        }
      >
        {rows.slice(0, phone ? PHONE_ROWS : undefined).map((row) => (
          <DocumentCard
            key={row.id}
            row={row}
            names={names}
            shape={phone ? 'row' : 'card'}
            selecting={false}
            selected={false}
            dimmed={false}
            onToggle={() => undefined}
            onOpen={() => {
              onOpen(row.id);
            }}
          />
        ))}
      </ul>
    </section>
  );
}
