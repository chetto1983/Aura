import type { QueryClient } from '@tanstack/react-query';
import { CONVERSATIONS_KEY } from '../conversations/useConversations';

/** The chat a send of the empty page makes is listed once it has a turn: the list is asked again
 * then. */
export function createFirstSend(isFirst: boolean, queryClient: QueryClient) {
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
  };
}
