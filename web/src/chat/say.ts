import { sendToChat } from './composer/chatSender';
import { giveBackUnsent } from './unsentText';

/** Sends `words` as a message of the person's, by the composer's own rules; what the chat does not
 * take, or does not get to Aura, stays in its box. */
export function say(threadId: string, words: string) {
  const back = () => {
    giveBackUnsent(threadId, words);
  };
  if (!sendToChat(words, back)) back();
}
