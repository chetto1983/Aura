import { sendToChat } from './composer/chatSender';
import { giveBackUnsent, isAway } from './unsentText';

/** Sends `words` as a message of the person's, by the composer's own rules; what the chat does not
 * take, or does not get to Aura, stays in its box. So does what comes when the person has gone to
 * another chat, which would take it for its own. */
export function say(threadId: string, words: string) {
  const back = () => {
    giveBackUnsent(threadId, words);
  };
  if (isAway(threadId) || !sendToChat(words, back)) back();
}
