import type { DisplayScheduledTask } from './displays/types';
import { messageInterruptedReason } from './interruptedRound';
import type { WorkMessage, WorkPart } from './toolGrouping';

// Where a scheduled task's card stands: under the words of the answer whose calls made it. History
// draws one message per model call and writes a later result as one more, with no question in
// between, so an answer ends at its words and not at the next question.

function cardOf(part: WorkPart): DisplayScheduledTask | undefined {
  if (part.display?.type !== 'scheduled_task') return undefined;
  const card = (part.display as { readonly scheduled_task?: Partial<DisplayScheduledTask> })
    .scheduled_task;
  return typeof card?.taskId === 'string' &&
    typeof card.name === 'string' &&
    typeof card.kind === 'string'
    ? (card as DisplayScheduledTask)
    : undefined;
}

function endsAnswer(messages: readonly WorkMessage[], index: number): boolean {
  const message = messages[index];
  if (message === undefined) return false;
  const last = message.parts.findLast(
    (part) => part.type !== 'text' || (part.text ?? '').trim() !== '',
  );
  return (
    last?.type === 'text' ||
    messageInterruptedReason(message as never) !== undefined ||
    message.status?.type === 'incomplete' ||
    (messages[index + 1]?.role ?? 'user') === 'user'
  );
}

/** The cards drawn under a message: those of the answer it ends. */
export function scheduledUnder(
  messages: readonly WorkMessage[],
  index: number,
): readonly DisplayScheduledTask[] {
  if (messages[index]?.role === 'user' || !endsAnswer(messages, index)) return [];
  const cards: DisplayScheduledTask[] = [];
  for (let at = index; at >= 0; at -= 1) {
    const message = messages[at];
    if (message === undefined || message.role === 'user') break;
    if (at < index && endsAnswer(messages, at)) break;
    cards.unshift(...message.parts.flatMap((part) => cardOf(part) ?? []));
  }
  return cards.filter((card, i) => cards.findIndex((c) => c.taskId === card.taskId) === i);
}
