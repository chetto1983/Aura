import { createContext } from 'react';
import type { ThreadMessageLike } from '@assistant-ui/react';
import type { ToldMail } from '../activity/followWords';

// The message that tells of a followed mail carries what it told (sseAdapter_snapshot.ts): it is drawn
// from that, and never from its text, which quotes other people.

type Told = Pick<ThreadMessageLike, 'metadata'>;

export function followsOf(message: Told | undefined): readonly ToldMail[] | undefined {
  return message?.metadata?.custom?.follows as readonly ToldMail[] | undefined;
}

/** Aura's note beside it, when the channel it was for could not be told. */
export function followsNoteOf(message: Told | undefined): string | undefined {
  return message?.metadata?.custom?.followsNote as string | undefined;
}

/** Which of the mails told by the message at `index` nothing after it in the chat tells of again, by
 * their place in it. */
export function lastTold(messages: readonly Told[], index: number): number[] {
  const told = followsOf(messages[index]) ?? [];
  const after = messages.slice(index + 1).flatMap((message) => followsOf(message) ?? []);
  return told.flatMap(({ id }, i) =>
    id === undefined || [...told.slice(i + 1), ...after].some((other) => other.id === id)
      ? []
      : [i],
  );
}

/** The chat a message can act in. */
export interface FollowChat {
  readonly threadId: string;
  /** Nothing new can be asked for now: Aura is at work, a card waits, or Stop is at work. */
  readonly locked: boolean;
}

/** null where there is no chat to act in, and beside an old part of one: what came after is not there. */
export const FollowChatContext = createContext<FollowChat | null>(null);
