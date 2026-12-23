import {
  ConversationSidebar,
  type ConversationSidebarProps,
} from '../conversations/ConversationSidebar';
import { NewChatButton } from './NewChatButton';

interface ChatNavigationProps extends ConversationSidebarProps {
  readonly creating: boolean;
  readonly onNew: () => void;
}

/** "New chat" over the conversation list, as the rail and a tablet's drawer show it. */
export function ChatNavigation({ creating, onNew, ...list }: ChatNavigationProps) {
  return (
    <>
      <NewChatButton creating={creating} onNew={onNew} className="w-full justify-start" />
      <ConversationSidebar {...list} />
    </>
  );
}
