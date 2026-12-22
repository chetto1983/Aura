import { isDisplayPayload } from './types';
import type { DisplaySource } from './types';

interface MaybeDisplayPart {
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
