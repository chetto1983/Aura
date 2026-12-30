import type { ThreadMessageLike } from '@assistant-ui/react';
import { workStep, type WorkMessage, type WorkPart } from './toolGrouping';
import { workTimes } from './workSummary';

// liveTimes — the history has no tool times, and it replaces the live messages at the end of every
// run. The calls this tab watched keep theirs, and with them the times of the whole run: it may
// have begun with reasoning, which the history does not bring back.

type SeenTimes = Pick<WorkPart, 'startedAt' | 'finishedAt' | 'worked'>;

function asWork(messages: readonly ThreadMessageLike[]): readonly WorkMessage[] {
  return messages.map(({ id, role, status, metadata, content }) => ({
    id,
    role,
    status,
    metadata,
    parts:
      typeof content === 'string'
        ? [{ type: 'text', text: content }]
        : (content as readonly WorkPart[]),
  }));
}

function seenTimes(messages: readonly WorkMessage[]): ReadonlyMap<string, SeenTimes> {
  const seen = new Map<string, SeenTimes>();
  messages.forEach((message, m) => {
    message.parts.forEach((_, p) => {
      const step = workStep(messages, m, p);
      if (step?.part.type !== 'tool-call') return;
      const { run, part, key } = step;
      if (run.parts.every((own) => own.startedAt === undefined && own.worked === undefined)) return;
      const { startedAt, finishedAt } = workTimes(run);
      seen.set(key, {
        ...(part.startedAt !== undefined ? { startedAt: part.startedAt } : {}),
        ...(part.finishedAt !== undefined ? { finishedAt: part.finishedAt } : {}),
        worked:
          startedAt !== undefined && finishedAt !== undefined ? { startedAt, finishedAt } : null,
      });
    });
  });
  return seen;
}

/** The history with the times `previous` saw. The turns both hold go by the same message ids: a call
 *  is found by its turn and id, since call ids repeat across turns. */
export function keepLiveTimes(
  previous: readonly ThreadMessageLike[],
  history: ThreadMessageLike[],
): ThreadMessageLike[] {
  const seen = seenTimes(asWork(previous));
  if (seen.size === 0) return history;
  const messages = asWork(history);
  return history.map((message, m) =>
    typeof message.content === 'string'
      ? message
      : {
          ...message,
          content: message.content.map((part, p) => ({
            ...part,
            ...seen.get(workStep(messages, m, p)?.key ?? ''),
          })),
        },
  );
}
