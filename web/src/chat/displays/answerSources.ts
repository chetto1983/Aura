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

/** Whether the user message at `index` asks a new question. What the person writes while Aura works
 * follows her calls, not an answer: display.TurnSources (Go) numbers the sources by the same rule. */
function opensTurn(messages: readonly TurnMessage[], index: number): boolean {
  const before = messages.slice(0, index).findLast((message) => message.role !== 'user');
  if (!Array.isArray(before?.content)) return true;
  const last = (before.content as readonly ({ readonly type?: unknown } | null)[]).at(-1);
  return last?.type !== 'tool-call';
}

/** The sources the message at `index` cites: the last list its turn had sent by then. A replayed
 * turn arrives as one assistant message per model call, so the list may be in an earlier one. It
 * is returned as it is, never copied, so a component that reads it renders again only when it
 * changes. */
export function turnSources(
  messages: readonly TurnMessage[],
  index: number,
): readonly DisplaySource[] {
  for (let i = index; i >= 0; i -= 1) {
    if (messages[i]?.role === 'user' && opensTurn(messages, i)) return NO_SOURCES;
    const content = messages[i]?.content;
    if (!Array.isArray(content)) continue;
    const last = (content as readonly (MaybeDisplayPart | null)[]).findLast(
      (part) => isDisplayPayload(part?.display) && part.display.sources !== undefined,
    );
    if (isDisplayPayload(last?.display)) return last.display.sources ?? NO_SOURCES;
  }
  return NO_SOURCES;
}
