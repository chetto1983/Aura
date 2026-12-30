import type { ThreadMessageLike } from '@assistant-ui/react';

// The reason codes a round that ended with no answer records on its turn (migration 0164), the
// same bounded vocabulary as the column's CHECK. Kept out of InterruptedRoundNotice.tsx so that
// file exports only the component (react-refresh boundary).
const INTERRUPTED_REASONS = [
  'stopped',
  'timeout',
  'unavailable',
  'permission',
  'credit',
  'invalid',
  'internal',
] as const;

export type InterruptedReason = (typeof INTERRUPTED_REASONS)[number];

/** A code this cockpit can say; any other value leaves the turn's text as it is. */
export function isInterruptedReason(value: unknown): value is InterruptedReason {
  return (INTERRUPTED_REASONS as readonly unknown[]).includes(value);
}

/** The reason the snapshot projection put on the assistant message's metadata. */
export function messageInterruptedReason(
  message: ThreadMessageLike,
): InterruptedReason | undefined {
  const custom = message.metadata?.custom as { interruptedReason?: unknown } | undefined;
  const reason = custom?.interruptedReason;
  return isInterruptedReason(reason) ? reason : undefined;
}
