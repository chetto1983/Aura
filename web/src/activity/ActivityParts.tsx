import { useContext, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation } from 'react-router';
import { conversationLink } from '../shell/useRoutedSurface';
import { FollowedLinkContext } from './followedLinkContext';

// The pieces both tabs of the Activity panel are built from: an entry, a headed section, a day's
// list with its empty and capped lines, and the snapshot's loading and error lines.

export function Entry({
  led,
  title,
  meta,
  line,
  conversationId,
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
          {conversationId === undefined ? (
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

export function Section({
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

/** A day's list: "Niente" when empty, and how many the cap left out. */
export function DaySection<T extends { readonly id: string }>({
  heading,
  rows,
  omitted,
  renderRow,
}: {
  readonly heading: string;
  readonly rows: readonly T[];
  readonly omitted: number;
  readonly renderRow: (row: T) => ReactNode;
}) {
  const { t } = useTranslation();
  return (
    <Section heading={heading}>
      {rows.length === 0 ? (
        <p className="text-[13px] text-text-muted">{t('activity.empty')}</p>
      ) : (
        <ul>{rows.map(renderRow)}</ul>
      )}
      {omitted > 0 ? (
        <p className="pt-1 text-[13px] text-text-muted">{t('activity.more', { count: omitted })}</p>
      ) : null}
    </Section>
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
