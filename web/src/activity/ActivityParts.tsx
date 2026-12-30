import { useContext, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ChevronDown } from 'lucide-react';
import { Link, useLocation } from 'react-router';
import { conversationLink } from '../shell/useRoutedSurface';
import { FollowedLinkContext } from './followedLinkContext';
import { TASK_OPENER_ATTRIBUTE } from './scheduledTaskSheetContext';

// The pieces both tabs of the Activity panel are built from: an entry, a headed section, a day's
// list with its empty and capped lines, and the snapshot's loading and error lines.

export function Entry({
  led,
  title,
  meta,
  line,
  conversationId,
  opens,
  clampTitle = false,
  clampLine = false,
  children,
}: {
  readonly led: string;
  readonly title: string;
  readonly meta?: string;
  readonly line: string;
  /** Makes the title a link to this conversation. */
  readonly conversationId?: string;
  /** Makes the title a button that opens the row's task. */
  readonly opens?: { readonly taskId: string; readonly onOpen: () => void };
  /** Cuts the title at two lines, for a title whose length nothing bounds to the column. */
  readonly clampTitle?: boolean;
  /** Cuts the second line at two lines, for one that carries a sender's own words. */
  readonly clampLine?: boolean;
  readonly children?: ReactNode;
}) {
  const followed = useContext(FollowedLinkContext);
  const from = useLocation();
  const titleClass = `min-w-0 break-words text-[14px] font-medium text-text${clampTitle ? ' line-clamp-2' : ''}`;
  return (
    <li data-row className="flex items-start gap-2 py-1.5">
      <span aria-hidden="true" className={`mt-1.5 h-2 w-2 shrink-0 rounded-full ${led}`} />
      <div className="min-w-0 flex-1">
        <div className="flex items-baseline justify-between gap-2">
          {opens !== undefined ? (
            <button
              type="button"
              {...{ [TASK_OPENER_ATTRIBUTE]: opens.taskId }}
              onClick={opens.onOpen}
              className={`${titleClass} rounded-sm text-left underline-offset-2 outline-none hover:underline focus-visible:ring-2 focus-visible:ring-ring`}
            >
              {title}
            </button>
          ) : conversationId === undefined ? (
            <span className={titleClass}>{title}</span>
          ) : (
            <Link
              {...conversationLink(conversationId, from)}
              onClick={followed}
              className={`${titleClass} underline-offset-2 hover:underline`}
            >
              {title}
            </Link>
          )}
          {meta === undefined ? null : (
            <span className="shrink-0 font-mono text-[12px] tabular-nums text-text-muted">
              {meta}
            </span>
          )}
        </div>
        {line === '' ? null : (
          <p
            className={`break-words text-[13px] text-text-muted${clampLine ? ' line-clamp-2' : ''}`}
          >
            {line}
          </p>
        )}
        {children}
      </div>
    </li>
  );
}

const HEADING = 'font-mono text-[11px] uppercase tracking-wider text-text-muted';

export function Section({
  heading,
  children,
}: {
  readonly heading: string;
  readonly children: ReactNode;
}) {
  return (
    <section className="px-4 py-3">
      <h3 className={`mb-1 ${HEADING}`}>{heading}</h3>
      {children}
    </section>
  );
}

function FoldedSection({
  heading,
  count,
  children,
}: {
  readonly heading: string;
  readonly count: number;
  readonly children: ReactNode;
}) {
  return (
    <details className="group/day px-4 py-1">
      <summary className="flex min-h-9 cursor-pointer list-none items-center gap-2 rounded-md outline-none focus-visible:ring-2 focus-visible:ring-ring pointer-coarse:min-h-11 [&::-webkit-details-marker]:hidden">
        <h3 className={`min-w-0 flex-1 ${HEADING}`}>
          {heading} · {count}
        </h3>
        <ChevronDown
          aria-hidden="true"
          className="size-4 shrink-0 text-text-faint transition-transform group-open/day:rotate-180 motion-reduce:transition-none"
        />
      </summary>
      <div className="pb-2">{children}</div>
    </details>
  );
}

/** A day's list: "Niente" when empty, and how many the cap left out. `folded` starts one that has
 * something closed, under its heading and count. */
export function DaySection<T extends { readonly id: string }>({
  heading,
  rows,
  omitted,
  renderRow,
  folded = false,
}: {
  readonly heading: string;
  readonly rows: readonly T[];
  readonly omitted: number;
  readonly renderRow: (row: T) => ReactNode;
  readonly folded?: boolean;
}) {
  const { t } = useTranslation();
  const list = (
    <>
      {rows.length === 0 ? (
        <p className="text-[13px] text-text-muted">{t('activity.empty')}</p>
      ) : (
        <ul>{rows.map(renderRow)}</ul>
      )}
      {omitted > 0 ? (
        <p className="pt-1 text-[13px] text-text-muted">{t('activity.more', { count: omitted })}</p>
      ) : null}
    </>
  );
  return folded && rows.length > 0 ? (
    <FoldedSection heading={heading} count={rows.length + omitted}>
      {list}
    </FoldedSection>
  ) : (
    <Section heading={heading}>{list}</Section>
  );
}

/** What a tab shows before the snapshot arrives: loading, or the read's failure. */
export function SnapshotStatus({ isError }: { readonly isError: boolean }) {
  const { t } = useTranslation();
  return isError ? (
    <p role="alert" className="p-4 text-[13px] text-danger">
      {t('activity.error')}
    </p>
  ) : (
    <p role="status" className="p-4 text-[13px] text-text-muted">
      {t('activity.loading')}
    </p>
  );
}
