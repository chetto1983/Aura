import type { ThreadMessageLike } from '@assistant-ui/react';

const PAUSE_MS = 30 * 60_000;

type Dated = Pick<ThreadMessageLike, 'metadata'>;

function time(message: Dated | undefined, name: 'at' | 'until'): number | undefined {
  const value = message?.metadata?.custom?.[name];
  return typeof value === 'number' ? value : undefined;
}

// Days and hours are those of the device, as in any chat: the zone kept in Aura is for what Aura does
// by itself, and the activity panel shows that.
const dayOf = (ms: number) => new Date(ms).toDateString();

/** The time to write above a message: when it is the first of the chat, the first after a pause or
 *  on another day. `first` says no earlier part of the chat waits above the messages.
 *  An answer that still streams has no time, so nothing comes between it and its question. */
export function momentAbove(
  messages: readonly Dated[],
  index: number,
  first = false,
): number | undefined {
  const at = time(messages[index], 'at');
  if (index === 0) return first ? at : undefined;
  const before = time(messages[index - 1], 'until') ?? time(messages[index - 1], 'at');
  if (at === undefined || before === undefined) return undefined;
  return at - before >= PAUSE_MS || dayOf(at) !== dayOf(before) ? at : undefined;
}

export function momentText(at: number, language: string, now = Date.now()) {
  const day = dayOf(at) === dayOf(now) ? {} : ({ day: 'numeric', month: 'short' } as const);
  const write = (style: Intl.DateTimeFormatOptions) =>
    new Intl.DateTimeFormat(language, style).format(at);
  return {
    short: write({ ...day, hour: 'numeric', minute: '2-digit' }),
    full: write({ dateStyle: 'full', timeStyle: 'short' }),
  };
}
