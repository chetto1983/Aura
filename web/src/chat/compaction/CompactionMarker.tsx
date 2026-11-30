import { type ReactNode, useEffect, useRef, useState } from 'react';
import { ChevronDown, Scissors } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { formatTokens } from '../footerMetrics';
import type { CompactionState } from './api';

// CompactionMarker — where the transcript stops being what the model reads.
//
// Everything above this line is replayed to the model as ONE summary; everything below it is
// replayed verbatim. That boundary existed long before this component (the ladder has been
// compacting at half the window since 2026-08-16) and was invisible: the operator saw a full
// transcript and had no way to tell which part of it the model could still see. A footer
// counter cannot say it either — the fact is positional.
//
// It is a marker, not a message: the summary is disclosed on demand rather than rendered
// inline, because it is machine-facing text and putting a page of it in the middle of the
// conversation would bury the turns it sits between.

export interface CompactionMarkerProps {
  readonly state: CompactionState;
  /** Scroll the marker into view: it answers the command the operator just typed. A marker
   * read back on a reload is where the operator left it, not a place to jump to. */
  readonly reveal?: boolean;
  /** Called once the marker has scrolled into view, so it does so once per command rather than
   * on every remount — a switch away and back draws the same marker again. */
  readonly onRevealed?: () => void;
}

export function CompactionMarker({ state, reveal = false, onRevealed }: CompactionMarkerProps) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const section = useRef<HTMLElement>(null);
  useEffect(() => {
    if (!reveal) return;
    section.current?.scrollIntoView({ block: 'nearest' });
    onRevealed?.();
  }, [reveal, onRevealed]);
  const before = state.tokens_before ?? 0;
  const after = state.tokens_after ?? 0;
  // Only the POST knows them, and the context gauge cannot show them before the next turn: it
  // reads the last request's input. So the marker says what that turn will start from.
  const showNextTurn = before > 0 && after > 0;

  return (
    <section
      ref={section}
      data-testid="compaction-marker"
      aria-label={t('chat.compaction.marker')}
      className="@container my-2 flex flex-col gap-2"
    >
      <div className="flex items-center gap-3">
        {/* The rules are decorative: the meaning is in the label between them, which is why
            they are aria-hidden rather than an <hr> a screen reader would announce twice. */}
        <span aria-hidden="true" className="h-px flex-1 bg-border" />
        <button
          type="button"
          onClick={() => {
            setOpen((wasOpen) => !wasOpen);
          }}
          aria-expanded={open}
          disabled={state.summary.length === 0}
          className="group flex rounded-[0.875rem] border border-border bg-surface-2 text-left px-3.5 py-1 text-[0.75rem] text-text-muted transition-colors hover:text-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent disabled:cursor-default disabled:hover:text-text-muted"
        >
          {/* The parts wrap between each other, never inside the label: measured on the lab VM
              2026-11-29 at 1568 px, "Contesto compattato" broke onto two lines once the token
              line joined it. Every part opens with its own separator, and the row is pulled
              one separator to the left inside a clipping box, so the separator that begins
              any line falls outside it: a wrapped line never starts with a dot. The radius
              stays at a one-line pill's half height, so a second line is not cut by the curve. */}
          <span className="flex overflow-hidden">
            <span className="-ml-4 flex flex-wrap gap-y-0.5">
              <Part>
                <span className="flex items-center gap-2 whitespace-nowrap">
                  <Scissors data-icon aria-hidden="true" className="size-3.5 text-accent-text" />
                  <span className="font-medium text-text">{t('chat.compaction.marker')}</span>
                  {state.summary.length > 0 ? (
                    <ChevronDown
                      data-icon
                      aria-hidden="true"
                      className={`size-3.5 transition-transform motion-reduce:transition-none ${open ? 'rotate-180' : ''}`}
                    />
                  ) : null}
                </span>
              </Part>
              {state.source_turns > 0 ? (
                <Part className="hidden @sm:flex">
                  {t('chat.compaction.markerDetail', {
                    count: state.source_turns,
                  })}
                </Part>
              ) : null}
              {showNextTurn ? (
                <Part className="flex [font-variant-numeric:tabular-nums]">
                  {t('chat.compaction.nextTurn', {
                    before: formatTokens(before),
                    after: formatTokens(after),
                  })}
                </Part>
              ) : null}
            </span>
          </span>
        </button>
        <span aria-hidden="true" className="h-px flex-1 bg-border" />
      </div>
      {open && state.summary.length > 0 ? (
        <div className="rounded-[var(--radius-lg)] border border-border bg-surface-2 p-3">
          <p className="whitespace-pre-wrap text-[0.8125rem] leading-relaxed text-text-muted">
            {state.summary}
          </p>
          <p className="mt-2 text-[0.75rem] text-text-faint">{t('chat.compaction.kept')}</p>
        </div>
      ) : null}
    </section>
  );
}

/** One part of the pill, behind its own separator: a box as wide as the row's `-ml-4`. The
 * separator is decoration, hidden from the button's accessible name, which a browser spaces
 * between the parts because each is a flex box. The class names the part's display, so a part
 * can hide. */
function Part({ className = 'flex', children }: { className?: string; children: ReactNode }) {
  return (
    <span className={className}>
      <span aria-hidden="true" className="w-4 shrink-0 text-center">
        ·
      </span>
      {children}
    </span>
  );
}
