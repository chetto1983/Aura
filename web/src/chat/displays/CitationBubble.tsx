import { useEffect, useRef, useState, type PointerEvent } from 'react';
import { Code2, File, FileText, Globe, type LucideIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { safeExternalURL } from '../mcpapps/hostProtocol';
import type { DisplayKind, DisplaySource } from './types';
import { Button } from '@/components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';

// CitationBubble: a source's number, and a card whose title opens the page. A popover, not a
// hover card: Radix keeps a hover card's content out of the Tab order, so its link could not
// be reached from the keyboard. The mouse opens the card without taking focus and closes it by
// leaving; a press opens it to stay and moves to the link.
// Presentation follows Tool UI Citation (49a870286facdbf28160cd647f0d337ebdc9b275,
// MIT LICENSE.tool-ui).

const OPEN_DELAY_MS = 80;
// Long enough for the pointer to cross the gap between the number and the card.
const CLOSE_DELAY_MS = 120;

const ICON_FOR_KIND: Partial<Record<DisplayKind, LucideIcon>> = {
  web_result: Globe,
  document: FileText,
  code: Code2,
};

function KindIcon({ kind }: { readonly kind: DisplayKind | undefined }) {
  const Icon = (kind !== undefined ? ICON_FOR_KIND[kind] : undefined) ?? File;
  return <Icon data-icon aria-hidden="true" className="mt-0.5 shrink-0 text-text-faint" />;
}

export interface CitationBubbleProps {
  /** The 1-based number the answer cites. */
  readonly number: number;
  readonly source: DisplaySource;
}

export function CitationBubble({ number, source }: CitationBubbleProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  // True while only the mouse holds the card open: focus is then left where it was.
  const byMouse = useRef(false);
  const timer = useRef<number | undefined>(undefined);
  const link = useRef<HTMLAnchorElement | null>(null);
  const title = source.title ?? t('citation.unknownTitle');
  const address = safeExternalURL(source.url);

  useEffect(
    () => () => {
      window.clearTimeout(timer.current);
    },
    [],
  );

  const enter = (event: PointerEvent) => {
    if (event.pointerType !== 'mouse') return;
    window.clearTimeout(timer.current);
    if (open) return;
    timer.current = window.setTimeout(() => {
      byMouse.current = true;
      setOpen(true);
    }, OPEN_DELAY_MS);
  };
  const leave = () => {
    window.clearTimeout(timer.current);
    if (!open || !byMouse.current) return;
    timer.current = window.setTimeout(() => {
      setOpen(false);
    }, CLOSE_DELAY_MS);
  };
  const focusOnOpen = (event: Event) => {
    // Radix never picks a link on its own.
    if (byMouse.current || link.current !== null) event.preventDefault();
    if (!byMouse.current) link.current?.focus();
  };
  const focusOnClose = (event: Event) => {
    if (byMouse.current) event.preventDefault();
  };

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        window.clearTimeout(timer.current);
        if (next) byMouse.current = false;
        setOpen(next);
      }}
    >
      <PopoverTrigger asChild>
        <Button
          type="button"
          data-slot="citation"
          data-tool-ui-id={source.ref_id}
          variant="secondary"
          onPointerEnter={enter}
          onPointerLeave={leave}
          onClick={(event) => {
            if (!open || !byMouse.current) return;
            // The press keeps the card the mouse opened; the trigger alone would close it.
            event.preventDefault();
            window.clearTimeout(timer.current);
            byMouse.current = false;
            link.current?.focus();
          }}
          aria-label={t('citation.aria', { n: number, title })}
          className="mx-0.5 inline-flex h-auto min-h-[1.25rem] min-w-[1.25rem] rounded-[var(--radius-sm)] px-1.5 py-0 align-baseline text-[0.75rem] tabular-nums transition-colors focus-visible:ring-2 focus-visible:ring-accent"
        >
          {number}
        </Button>
      </PopoverTrigger>
      <PopoverContent
        side="top"
        align="start"
        sideOffset={6}
        collisionPadding={8}
        aria-label={title}
        onPointerEnter={enter}
        onPointerLeave={leave}
        onOpenAutoFocus={focusOnOpen}
        onCloseAutoFocus={focusOnClose}
        className="flex max-w-[calc(100vw-1rem)] flex-col gap-1 rounded-[var(--radius-md)] border-border bg-surface-2 p-3 shadow-[var(--shadow-md)]"
      >
        <div className="flex items-start gap-2">
          <KindIcon kind={source.type} />
          {address === null ? (
            <span className="line-clamp-3 min-w-0 text-sm font-medium text-text [overflow-wrap:anywhere]">
              {title}
            </span>
          ) : (
            <a
              ref={link}
              href={address}
              target="_blank"
              rel="noreferrer"
              className="line-clamp-3 min-w-0 text-sm font-medium text-accent-text [overflow-wrap:anywhere] hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
            >
              {title}
            </a>
          )}
        </div>
        {source.snippet !== undefined && source.snippet.length > 0 ? (
          <p className="line-clamp-3 text-[0.75rem] leading-snug text-text-muted [overflow-wrap:anywhere]">
            {source.snippet}
          </p>
        ) : null}
        {address === null ? null : (
          <span className="truncate text-[0.75rem] text-text-faint">{address}</span>
        )}
        {source.unread !== undefined && source.unread.length > 0 ? (
          <p className="text-[0.75rem] text-text-muted">{t('citation.unread')}</p>
        ) : null}
      </PopoverContent>
    </Popover>
  );
}
