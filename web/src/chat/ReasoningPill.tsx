import { useCallback, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { formatElapsed } from './durationFormat';
import { useWorkOpen } from './workOpen';
import { WorkRow } from './WorkRow';

// ReasoningPill — one reasoning span as a row of a turn's work (spec 2026-12-22 §A turn's work in
// one line), COLLAPSED BY DEFAULT. States:
//   streaming → shimmer "Thinking…" + aria-hidden last-line ticker
//   settled   → "Reasoning", with the duration when live timestamps OR the snapshot's durationMs
//               give one (pre-migration rows have none)
// Expanded body: muted sans prose, max-h-80 scroll container; while streaming it live-appends and
// follows the tail unless the operator scrolled up. No per-pill live region — the thread
// role="status" row announces.

export interface ReasoningPillProps {
  /** The accumulated reasoning text for this span. */
  readonly text: string;
  /** Epoch-ms live-stream span timestamps (REASONING_* frames). */
  readonly startedAt?: number | undefined;
  readonly finishedAt?: number | undefined;
  /** Persisted wallclock from the snapshot's reasoningDurationMs decoration. */
  readonly durationMs?: number | undefined;
  /** True while the parent assistant message is still running. */
  readonly isRunning?: boolean | undefined;
  /** Where the thread keeps this row open; without it the row keeps it itself. */
  readonly openKey?: string;
}

/** The last non-empty line of the streamed text — the §2.2 ticker content. */
function lastLine(text: string): string {
  for (let i = text.length - 1; i >= 0;) {
    const start = text.lastIndexOf('\n', i);
    const line = text.slice(start + 1, i + 1).trim();
    if (line.length > 0) return line;
    if (start < 0) break;
    i = start - 1;
  }
  return '';
}

export function ReasoningPill({
  text,
  startedAt,
  finishedAt,
  durationMs,
  isRunning = false,
  openKey,
}: ReasoningPillProps) {
  const { t, i18n } = useTranslation();
  const [expanded, toggle] = useWorkOpen(openKey);
  const bodyRef = useRef<HTMLDivElement | null>(null);
  const followTail = useRef(true);

  const streaming = isRunning && finishedAt === undefined;
  const elapsedMs =
    startedAt !== undefined && finishedAt !== undefined && finishedAt > startedAt
      ? finishedAt - startedAt
      : durationMs;

  // While streaming, the expanded body follows the newest delta unless the
  // operator scrolled up (checked against the pre-append scroll position).
  useEffect(() => {
    const body = bodyRef.current;
    if (!expanded || !streaming || body === null) return;
    if (followTail.current) body.scrollTop = body.scrollHeight;
  }, [text, expanded, streaming]);

  const onBodyScroll = useCallback(() => {
    const body = bodyRef.current;
    if (body === null) return;
    followTail.current = body.scrollHeight - body.scrollTop - body.clientHeight < 24;
  }, []);

  // Empty degrade: a settled span with no text renders nothing (the snapshot
  // path never builds an empty part — this is the defensive live-path mirror).
  if (!streaming && text.length === 0) return null;

  const ticker = streaming ? lastLine(text) : '';

  return (
    <WorkRow
      testId="reasoning-pill"
      status={streaming ? 'running' : 'done'}
      label={
        streaming ? (
          <span className="aura-thinking-shimmer">{t('chat.reasoning.thinking')}</span>
        ) : (
          t('chat.reasoning.label')
        )
      }
      trailing={
        !streaming && elapsedMs !== undefined
          ? formatElapsed(elapsedMs, i18n.resolvedLanguage ?? i18n.language, t)
          : null
      }
      open={expanded}
      onToggle={toggle}
      ariaLabel={expanded ? t('chat.reasoning.collapseAria') : t('chat.reasoning.expandAria')}
      note={
        ticker.length > 0 && !expanded ? (
          <p
            aria-hidden="true"
            data-testid="reasoning-ticker"
            className="line-clamp-1 ps-6 text-xs text-text-faint"
          >
            {ticker}
          </p>
        ) : null
      }
      bodyTestId="reasoning-body"
      bodyLabel={t('chat.reasoning.regionAria')}
      bodyClassName="aura-part-reveal ms-6 max-h-80 overflow-y-auto whitespace-pre-wrap py-1 text-xs leading-relaxed text-text-muted"
      bodyRef={bodyRef}
      onBodyScroll={onBodyScroll}
    >
      {text.length > 0 ? text : t('chat.reasoning.pending')}
    </WorkRow>
  );
}
