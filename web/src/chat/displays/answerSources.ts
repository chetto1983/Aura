import { isDisplayPayload } from './types';
import type { DisplaySource } from './types';

// answerSources — the pure aggregation behind the answer-level "Sources (N)"
// affordance (D-13). An assistant turn can emit several tool displays, each
// carrying the per-turn source registry on its DisplayPayload; the answer-level
// button shows ONE deduped list across them all. Kept off the component so it is
// directly unit- and mutation-testable.
//
// Dedupe is by ref_id (the registry's stable key, D-05); the first occurrence
// wins so the displayed index/cited flag matches the registry the citations use.
// A cited entry that re-appears as consulted keeps its cited status (cited OR'd in).

interface MaybeDisplayPart {
  readonly type?: unknown;
  readonly display?: unknown;
}

interface TurnMessage {
  readonly role: string;
  readonly content: unknown;
}

const NO_SOURCES: readonly DisplaySource[] = [];

/** The sources of the turn the message at `index` belongs to: the last list the turn sent, whose
 * numbers its answer cites. The turn runs from one user message to the next, since a replayed
 * turn arrives as one assistant message per model call. The list is returned as it is, never
 * copied, so a component that reads it renders again only when it changes. */
export function turnSources(
  messages: readonly TurnMessage[],
  index: number,
): readonly DisplaySource[] {
  let end = index + 1;
  while (end < messages.length && messages[end]?.role !== 'user') end += 1;
  for (let i = end - 1; i >= 0 && messages[i]?.role !== 'user'; i -= 1) {
    const content = messages[i]?.content;
    if (!Array.isArray(content)) continue;
    const last = (content as readonly (MaybeDisplayPart | null)[]).findLast(
      (part) => isDisplayPayload(part?.display) && part.display.sources !== undefined,
    );
    if (isDisplayPayload(last?.display)) return last.display.sources ?? NO_SOURCES;
  }
  return NO_SOURCES;
}

/** Collect + dedupe the source registry across an assistant message's tool parts. */
export function aggregateAnswerSources(content: unknown): DisplaySource[] {
  if (!Array.isArray(content)) return [];
  const byRefId = new Map<string, DisplaySource>();
  for (const part of content as readonly MaybeDisplayPart[]) {
    if (part.type !== 'tool-call' || !isDisplayPayload(part.display)) continue;
    for (const source of part.display.sources ?? []) {
      const existing = byRefId.get(source.ref_id);
      if (existing === undefined) {
        byRefId.set(source.ref_id, source);
      } else if (source.cited && !existing.cited) {
        // Promote to cited if any occurrence cited it (the citation is the signal).
        byRefId.set(source.ref_id, { ...existing, cited: true });
      }
    }
  }
  return [...byRefId.values()].sort((a, b) => a.index - b.index);
}
