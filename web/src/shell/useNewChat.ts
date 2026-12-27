import { useCallback, useRef } from 'react';
import { composerKey, giveBackUnsent, moveUnsent } from '../chat/unsentText';
import { useCreateConversation } from '../conversations/useConversations';
import { conversationAddress } from './useOpenConversation';

interface NewChatShell {
  /** The open chat, '' on the empty page. */
  readonly activeThreadId: string;
  readonly identityId: string;
  readonly setSelectedId: (id: string) => void;
  readonly showAddress: (address: string) => void;
}

/** The chat the empty page makes at its first send; the text stays there when it cannot. */
export function useNewChat({
  activeThreadId,
  identityId,
  setSelectedId,
  showAddress,
}: NewChatShell) {
  const createConversation = useCreateConversation();
  const newChatKey = composerKey('', identityId);
  // A send with a file waits for its upload: a second one can leave before the chat is made.
  const making = useRef<Promise<string>>(undefined);

  return useCallback(
    async (text: string, effort: string) => {
      if (activeThreadId.length > 0) return activeThreadId;
      making.current ??= createConversation
        .mutateAsync(effort)
        .then((conv) => {
          moveUnsent(newChatKey, conv.ID);
          setSelectedId(conv.ID);
          showAddress(conversationAddress(conv.ID));
          return conv.ID;
        })
        .finally(() => {
          making.current = undefined;
        });
      return making.current.catch((err: unknown) => {
        giveBackUnsent(newChatKey, text);
        throw err;
      });
    },
    [activeThreadId, createConversation, newChatKey, setSelectedId, showAddress],
  );
}
