import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { safeExternalURL } from '../mcpapps/hostProtocol';
import type { DisplaySource, WebItem } from './types';
import { DisplayCardShell } from './DisplayCardShell';
import { Button } from '@/components/ui/button';
import { formatDay, localDay } from '@/lib/day';

// WebResultDisplay: what a search found, as one list: the title opens the page, then the site and
// its date, a few lines of the page, and the number an answer cites it by. After OpenBot's
// research-results.tsx (CopilotKit/OpenBot, MIT).
//
// SECURITY — T-26-15 (client-side SSRF / tracking): every external image is fetched
// through the backend image-proxy (`/api/image-proxy?url=…`, SSRF-safe, 26-03), never
// a raw client `<img src="http…">` to an arbitrary host. The proxied <img> carries
// referrerpolicy="no-referrer" + loading="lazy"; a broken image is dropped (no toast).

const IMAGE_PROXY = '/api/image-proxy';
const FIRST_SHOWN = 5;

/** Build the proxied image src — the ONLY way an external image enters the DOM. */
function proxiedSrc(url: string): string {
  return `${IMAGE_PROXY}?url=${encodeURIComponent(url)}`;
}

function Thumbnail({ url, alt }: { readonly url: string; readonly alt: string }) {
  const [broken, setBroken] = useState(false);
  if (broken) return null;
  return (
    <img
      src={proxiedSrc(url)}
      alt={alt}
      loading="lazy"
      referrerPolicy="no-referrer"
      onError={() => {
        setBroken(true);
      }}
      className="h-16 w-16 shrink-0 rounded-[var(--radius-md)] border border-border object-cover"
    />
  );
}

/** The day a page says it was published, or '' for a date that cannot be read. */
function publishedDay(at: string | undefined, language: string): string {
  const ms = Date.parse(at ?? '');
  return Number.isNaN(ms) ? '' : formatDay(localDay(ms), language);
}

const TITLE_CLASS = 'min-w-0 flex-1 text-sm font-medium [overflow-wrap:anywhere]';

interface ResultRowProps {
  readonly item: WebItem;
  /** The number an answer cites this page by. */
  readonly number: number | undefined;
}

function ResultRow({ item, number }: ResultRowProps) {
  const { t, i18n } = useTranslation();
  const address = safeExternalURL(item.url);
  const about = [
    item.domain ?? (address === null ? '' : new URL(address).hostname),
    publishedDay(item.published_at, i18n.language),
  ].filter((part) => part.length > 0);

  return (
    <li
      data-slot="link-preview"
      data-tool-ui-id={item.ref_id}
      className="flex min-w-0 gap-3 py-3 first:pt-0 last:pb-0"
    >
      {item.thumbnail !== undefined && item.thumbnail.length > 0 ? (
        <Thumbnail url={item.thumbnail} alt={item.title} />
      ) : null}
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <div className="flex items-start gap-3">
          {address === null ? (
            <span className={`${TITLE_CLASS} text-text`}>{item.title}</span>
          ) : (
            <a
              href={address}
              target="_blank"
              rel="noreferrer"
              aria-label={t('display.webResult.visitAria', { title: item.title })}
              className={`${TITLE_CLASS} text-accent-text hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent`}
            >
              {item.title}
            </a>
          )}
          {number !== undefined ? (
            <span className="shrink-0 text-[0.75rem] leading-5 tabular-nums text-text-faint">
              {`[${String(number)}]`}
            </span>
          ) : null}
        </div>
        {about.length > 0 ? (
          <p className="flex flex-wrap gap-x-2 text-[0.75rem] text-text-faint [overflow-wrap:anywhere]">
            {about.map((part) => (
              <span key={part}>{part}</span>
            ))}
          </p>
        ) : null}
        {item.snippet !== undefined && item.snippet.length > 0 ? (
          <p className="line-clamp-4 text-sm leading-relaxed text-text-muted [overflow-wrap:anywhere]">
            {item.snippet}
          </p>
        ) : null}
      </div>
    </li>
  );
}

export interface WebResultDisplayProps {
  readonly payload: {
    readonly web_results?: readonly WebItem[];
    readonly sources?: readonly DisplaySource[];
  };
}

export function WebResultDisplay({ payload }: WebResultDisplayProps) {
  const { t } = useTranslation();
  const [all, setAll] = useState(false);
  const items = payload.web_results ?? [];
  const label = t('display.type.web_result');
  const numbers = useMemo(
    () => new Map((payload.sources ?? []).map((source) => [source.ref_id, source.index])),
    [payload.sources],
  );

  if (items.length === 0) {
    return (
      <DisplayCardShell label={label}>
        <div className="flex flex-col items-center gap-1 py-8 text-center">
          <p className="text-sm font-medium text-text">{t('display.webResult.emptyHeading')}</p>
          <p className="text-[0.75rem] text-text-faint">{t('display.webResult.emptyBody')}</p>
        </div>
      </DisplayCardShell>
    );
  }

  return (
    <DisplayCardShell label={label} meta={t('chat.tool.meta.results', { count: items.length })}>
      <ul className="divide-y divide-border">
        {(all ? items : items.slice(0, FIRST_SHOWN)).map((item, i) => (
          <ResultRow
            key={`${item.url}-${String(i)}`}
            item={item}
            number={item.ref_id === undefined ? undefined : numbers.get(item.ref_id)}
          />
        ))}
      </ul>
      {items.length > FIRST_SHOWN ? (
        <Button
          type="button"
          variant="ghost"
          aria-expanded={all}
          onClick={() => {
            setAll((shown) => !shown);
          }}
          className="mt-2 text-[0.75rem] text-text-muted hover:text-text"
        >
          {all
            ? t('display.webResult.showFewer')
            : t('display.webResult.showMore', { count: items.length - FIRST_SHOWN })}
        </Button>
      ) : null}
    </DisplayCardShell>
  );
}
