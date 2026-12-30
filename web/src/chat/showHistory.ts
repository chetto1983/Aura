import type { Dispatch, SetStateAction } from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import { keepLiveTimes } from './liveTimes';
import { backendSeqOf } from './messageSeq';
import { putOnScreen } from './threadHistory';

// The history has database ids and the live messages their own: a turn that changed id would become
// a branch in the runtime. A message is the turn whose number it has, wherever that stands now:
// another device may have written before it. One without a number (its run reported none, or it
// redirected a run) is told by its place after the last turn found: the next user message, if its
// words are the same, or the assistant message right after, since a resumed turn holds two live.
// Past a user message with other words only a number tells.
export function preserveMessageIDs(
  previous: readonly ThreadMessageLike[],
  snapshot: ThreadMessageLike[],
): ThreadMessageLike[] {
  const numbered = new Map(snapshot.map((message, index) => [backendSeqOf(message), index]));
  const ids = new Map<number, string>();
  let found = -1;
  let lost = false;
  for (const message of previous) {
    const seq = backendSeqOf(message);
    let at = seq === undefined ? undefined : numbered.get(seq);
    if (at === undefined && lost) continue;
    lost = false;
    if (at === undefined && message.role === 'user') {
      at = snapshot.findIndex(({ role }, index) => index > found && role === 'user');
      lost = JSON.stringify(snapshot[at]?.content) !== JSON.stringify(message.content);
      if (lost) continue;
    } else if (at === undefined) {
      at = found + 1;
      if (found < 0 || snapshot[at]?.role !== 'assistant') continue;
    }
    found = at;
    if (message.id !== undefined) ids.set(at, message.id);
  }
  if (ids.size === 0) return snapshot;
  return snapshot.map((message, index) => ({ ...message, id: ids.get(index) ?? message.id }));
}

/** The history in place of what the thread shows, with what only this tab saw. */
export function withHistory(
  previous: readonly ThreadMessageLike[],
  history: ThreadMessageLike[],
): ThreadMessageLike[] {
  const matched = preserveMessageIDs(previous, history);
  // The history itself when the turns do not match: nothing in them can be told the same.
  return matched === history ? history : keepLiveTimes(previous, matched);
}

/** Puts the history on screen, in place of what the thread shows. */
export function showHistory(
  setMessages: Dispatch<SetStateAction<ThreadMessageLike[]>>,
  history: ThreadMessageLike[],
): void {
  putOnScreen(history);
  setMessages((previous) => withHistory(previous, history));
}
