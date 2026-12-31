import { useCallback, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { formatElapsed } from './durationFormat';
import { useWorkOpen } from './workOpen';
import { WorkRow } from './WorkRow';

// ReasoningPill — one reasoning span as a row of a turn's work (spec 2026-12-22 §A turn's work in
// one line), COLLAPSED BY DEFAULT. States:
//   streaming → shimmer "Thinking…", and nothing of the thought: it is the model's own English,
//               tool names included, so a person reads it only by opening the row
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
  /** Where the thread keeps this row open. */
  readonly openKey?: string;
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
