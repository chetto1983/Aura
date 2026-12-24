import { createContext, useContext, useEffect } from 'react';

// chatActivity — the chat's own signals, carried from ExternalStoreChat to the toolbar row
// above it through ChatActivityProvider (the VoiceModeProvider pattern: one provider around
// both). The chat writes them while it is mounted, so what the presence says cannot disagree with
// the thread; on a phone's other pages AwayChatActivity writes from the conversation's state. Two
// contexts: the writer holds only the stable setter, so a
// change re-renders the presence and never the chat that published it. Kept in a non-component
// module so ChatActivityProvider.tsx stays component-only (react-refresh/only-export-components).

export interface ChatActivity {
  readonly threadId: string;
  readonly running: boolean;
  /** The thread the chat's run belongs to: '' while a new chat's thread is being created. It
   *  keeps its value after the run ends, so the end can be told apart from a thread switch. */
  readonly runThreadId: string;
  readonly approvalPending: boolean;
  readonly questionPending: boolean;
  /** Whether the thread's last turn ended in an error. */
  readonly lastTurnFailed: boolean;
  /** Whether the thread's last turn stopped on an approval or a question: the run parked, it did
   *  not finish. */
  readonly lastTurnParked: boolean;
}

export const IDLE_CHAT_ACTIVITY: ChatActivity = {
  threadId: '',
  running: false,
  runThreadId: '',
  approvalPending: false,
  questionPending: false,
  lastTurnFailed: false,
  lastTurnParked: false,
};

export const ChatActivityContext = createContext<ChatActivity>(IDLE_CHAT_ACTIVITY);
export const PublishChatActivityContext = createContext<((activity: ChatActivity) => void) | null>(
  null,
);

/** What the chat is doing; idle outside a provider, or while no chat is mounted. */
export function useChatActivity(): ChatActivity {
  return useContext(ChatActivityContext);
}

/** Publishes the chat's signals while it is mounted, and idle once it is gone. */
export function usePublishChatActivity({
  threadId,
  running,
  runThreadId,
  approvalPending,
  questionPending,
  lastTurnFailed,
  lastTurnParked,
}: ChatActivity): void {
  const publish = useContext(PublishChatActivityContext);
  useEffect(() => {
    publish?.({
      threadId,
      running,
      runThreadId,
      approvalPending,
      questionPending,
      lastTurnFailed,
      lastTurnParked,
    });
  }, [
    publish,
    threadId,
    running,
    runThreadId,
    approvalPending,
    questionPending,
    lastTurnFailed,
    lastTurnParked,
  ]);
  useEffect(
    () => () => {
      publish?.(IDLE_CHAT_ACTIVITY);
    },
    [publish],
  );
}
