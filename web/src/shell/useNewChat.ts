import { useCallback, useRef, type RefObject } from 'react';
import {
  composerKey,
  giveBackUnsent,
  moveUnsent,
  readUnsent,
  writeUnsent,
} from '../chat/unsentText';
import { useCreateConversation } from '../conversations/useConversations';
import { conversationAddress } from './useOpenConversation';

interface NewChatShell {
  /** The open chat, '' on the empty page. */
  readonly activeThreadId: string;
  readonly identityId: string;
  /** The open chat as of the last render, for an answer that comes back later. */
  readonly selectedIdRef: RefObject<string>;
  readonly setSelectedId: (id: string) => void;
  readonly showAddress: (address: string, options?: { replace?: boolean }) => void;
  readonly resetUsage: () => void;
}

/** The chat the empty page makes at its first send, and the way back when that send fails. */
export function useNewChat({
  activeThreadId,
  identityId,
  selectedIdRef,
  setSelectedId,
  showAddress,
  resetUsage,
}: NewChatShell) {
  const createConversation = useCreateConversation();
  const newChatKey = composerKey('', identityId);
  // A send with a file waits for its upload: a second one can leave before the chat is made.
  const making = useRef<Promise<string>>(undefined);

  const ensureThread = useCallback(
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

  const giveBackToNewChat = useCallback(
    (conversationId: string, text: string) => {
      // '' is still there when the answer beat the render that names the chat.
      const stillThere = ['', conversationId].includes(selectedIdRef.current);
      if (!stillThere) {
        giveBackUnsent(newChatKey, text);
        return;
      }
      // Behind the message, what was typed while it ran; a draft already on the empty page stays.
      const since = readUnsent(conversationId);
      writeUnsent(conversationId, '');
      if (since !== '') giveBackUnsent(newChatKey, since);
      giveBackUnsent(newChatKey, text);
      setSelectedId('');
      resetUsage();
      showAddress(conversationAddress(''), { replace: true });
    },
    [newChatKey, resetUsage, selectedIdRef, setSelectedId, showAddress],
  );

  return { ensureThread, giveBackToNewChat };
}
