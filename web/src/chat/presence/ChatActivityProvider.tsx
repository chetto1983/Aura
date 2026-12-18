import { useState, type ReactNode } from 'react';
import {
  ChatActivityContext,
  IDLE_CHAT_ACTIVITY,
  PublishChatActivityContext,
  type ChatActivity,
} from './chatActivity';

// ChatActivityProvider — holds what the chat last published (chatActivity.ts), around the
// toolbar row and the chat beneath it.

export function ChatActivityProvider({ children }: { readonly children: ReactNode }) {
  const [activity, setActivity] = useState<ChatActivity>(IDLE_CHAT_ACTIVITY);
  return (
    <PublishChatActivityContext.Provider value={setActivity}>
      <ChatActivityContext.Provider value={activity}>{children}</ChatActivityContext.Provider>
    </PublishChatActivityContext.Provider>
  );
}
