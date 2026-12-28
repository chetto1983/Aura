import type { ThreadMessageLike } from '@assistant-ui/react';
import type { JSONPatchOp } from './sseAdapter_frames';

// messageSeq — the one mapping from a visible message to the backend turn seq behind it.
//
// Three features need it and they must agree: a branch edit forks at a seq, the compaction
// marker is drawn at a seq, and a search hit opens the thread at a seq. If they disagreed the
// marker would sit one turn away from the history it describes, which is precisely the kind
// of off-by-one nobody reports as a bug.
//
// A seq is known or it is not. Rehydrated messages carry theirs from the snapshot ids
// (msg-<seq>), and live ones receive theirs from the seqs their run reports. A message with
// neither has no seq: guessing it from the visible position, as the cockpit once did, named
// another turn as soon as the thread had branches (spec 2026-10-27, §4.4).

function positiveSeq(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isInteger(value) && value > 0 ? value : undefined;
}

/** The backend turn a visible message diverges from: its first turn. Undefined when it is not
 * known, which refuses an edit or a regenerate rather than forking at the wrong turn. */
export function backendSeqOf(message: ThreadMessageLike | undefined): number | undefined {
  return positiveSeq(message?.metadata?.custom?.backendSeq);
}

export function backendSeqAt(
  messages: readonly ThreadMessageLike[],
  index: number,
): number | undefined {
  return backendSeqOf(messages[index]);
}

/** The last turn folded into a message: what a send that follows it continues
 * (aura.parent_seq). A message whose run did not report one falls back to its own seq. */
export function leafSeqOf(message: ThreadMessageLike | undefined): number | undefined {
  const custom = message?.metadata?.custom;
  return positiveSeq(custom?.leafSeq) ?? positiveSeq(custom?.backendSeq);
}

/** The last backend turn a list of messages holds, 0 when none is known. */
export function lastSeqOf(messages: readonly ThreadMessageLike[]): number {
  return Math.max(0, ...messages.map((message) => leafSeqOf(message) ?? 0));
}

/** Whether a visible message starts or ends at the backend turn seq. */
export function showsSeq(messages: readonly ThreadMessageLike[], seq: number): boolean {
  return messages.some((message) => backendSeqOf(message) === seq || leafSeqOf(message) === seq);
}

/** The seqs a run reports on its STATE_DELTA (spec 2026-10-27, D7): head_seq, the turn it
 * starts from, and leaf_seq, the turn it ends on. */
export function turnSeqsFromDelta(ops: readonly JSONPatchOp[]): {
  headSeq?: number;
  leafSeq?: number;
} {
  const byPath = new Map(ops.map((op) => [op.path, op.value]));
  const headSeq = positiveSeq(byPath.get('/head_seq'));
  const leafSeq = positiveSeq(byPath.get('/leaf_seq'));
  return {
    ...(headSeq !== undefined ? { headSeq } : {}),
    ...(leafSeq !== undefined ? { leafSeq } : {}),
  };
}

/** The id of the message the compaction marker belongs AFTER: the last one that existed when
 * the compaction was made, the one at or before madeAtSeq. Undefined when nothing is
 * compacted, or when that point falls before the first visible message — a thread scrolled to
 * a window that starts past it draws no marker rather than one at the top pretending to mark
 * a moment that is not on screen, and so does a stretch of the past (`atEnd` false) that ends
 * before it. */
export function compactionAnchorId(
  messages: readonly ThreadMessageLike[],
  madeAtSeq: number,
  atEnd = true,
): string | undefined {
  for (let index = messages.length - 1; index >= 0; index--) {
    const seq = backendSeqAt(messages, index);
    // Said this way round, a read that names no turn marks nothing.
    if (!(seq !== undefined && seq <= madeAtSeq)) continue;
    const goesOn = index === messages.length - 1 && (leafSeqOf(messages[index]) ?? 0) < madeAtSeq;
    return goesOn && !atEnd ? undefined : messages[index]?.id;
  }
  return undefined;
}

/** The id of the last message drawn that was said before a /clear: the line stands under it. Undefined
 * when none was, or when the messages are a stretch of the past (`atEnd` false) the clear came after. */
export function clearAnchorId(
  messages: readonly ThreadMessageLike[],
  clearedSeq: number,
  atEnd: boolean,
): string | undefined {
  const last = messages.findLastIndex(
    (message) => (backendSeqOf(message) ?? leafSeqOf(message) ?? Infinity) <= clearedSeq,
  );
  const goesOn = last === messages.length - 1 && (leafSeqOf(messages[last]) ?? 0) < clearedSeq;
  return goesOn && !atEnd ? undefined : messages[last]?.id;
}

/** The id of the visible message behind a backend turn seq, the inverse of backendSeqAt.
 * Undefined when no visible message carries it: a turn the thread does not draw, such as a
 * worker report or a tool result folded into its assistant card. */
export function messageIdAtSeq(
  messages: readonly ThreadMessageLike[],
  seq: number,
): string | undefined {
  return messages.find((_, index) => backendSeqAt(messages, index) === seq)?.id;
}
