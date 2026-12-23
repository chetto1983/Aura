import { createContext } from 'react';

/**
 * Opens the conversation a follow-up was asked in, or a new one when it has none, with `text` in
 * the message box, not sent. The shell provides it to the Activity panel.
 */
export type PrepareReminder = (conversationId: string | null, text: string) => void;

export const PrepareReminderContext = createContext<PrepareReminder>(() => undefined);
