import type { QueryClient } from '@tanstack/react-query';
import { CONVERSATIONS_KEY } from '../conversations/useConversations';
import { giveBackUnsent } from './unsentText';

/**
 * What a send of the empty page does that no other send does. The chat it makes is listed once it
 * has a turn, so the list is asked again then. A run the server does not take leaves no turn, so
 * the text goes back where it was typed, not to a chat nothing lists.
 */
export function createFirstSend(
  isFirst: boolean,
  queryClient: QueryClient,
  onNotTaken: ((threadId: string, text: string) => void) | undefined,
) {
  let unlisted = isFirst;
  const list = () => {
    if (!unlisted) return;
    unlisted = false;
    void queryClient.invalidateQueries({ queryKey: [CONVERSATIONS_KEY] });
  };
  return {
    list,
    /** An answer has begun, so the person's turn is stored. The turn starts as an empty text. */
    answered(content: string | readonly { readonly type: string; readonly text?: string }[]) {
      const parts = typeof content === 'string' ? [] : content;
      if (parts.some((part) => part.type !== 'text' || part.text !== '')) list();
    },
    giveBack(threadId: string, text: string) {
      if (isFirst && onNotTaken !== undefined) onNotTaken(threadId, text);
      else giveBackUnsent(threadId, text);
    },
  };
}
