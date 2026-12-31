import { useEffect, useRef } from 'react';
import { useAuiState, type ThreadMessageLike } from '@assistant-ui/react';
import { useTranslation } from 'react-i18next';
import { useSidePanelSlot } from '../../shell/sidePanelContext';
import { endsParked, endsStopped } from '../ExternalStoreChat_folds';
import { say } from '../say';
import { turnBrowser } from './liveBrowserSession';

/**
 * Lets Aura go on when the person hands a page back (prd.md §12): the chat says so for them. With no
 * turn running it is said at once. With one, Aura may go on by herself, so it is said at the turn's
 * end and only if her last step in the browser failed, as it does on a page in a person's hands.
 * Closing the view says nothing, and neither does a page taken again meanwhile. Words the chat does
 * not take now stay in its box, for the person to send.
 *
 * It stands in the chat and not in the turn's card, which moves from message to message while the
 * turn goes on, and after the Composer, whose effects must first tell the sender that the turn is
 * over.
 */
export function HandBack({
  threadId,
  running,
  messages,
}: {
  readonly threadId: string;
  readonly running: boolean;
  readonly messages: readonly ThreadMessageLike[];
}) {
  const { t } = useTranslation();
  const slot = useSidePanelSlot();
  const seq = slot?.handedBack?.seq ?? 0;
  const taken = slot !== null && slot.drivenSession !== null;
  const sending = useAuiState((s) => s.thread.isRunning);
  const busy = running || sending || endsParked(messages);
  // What was handed back before this chat was on screen is not its business.
  const seen = useRef(seq);
  const waits = useRef(false);

  useEffect(() => {
    const now = seq !== 0 && seq !== seen.current;
    if (now) seen.current = seq;
    if (seq === 0 || taken) waits.current = false;
    if (busy) {
      waits.current ||= now;
      return;
    }
    const stuck = waits.current && !endsStopped(messages) && turnBrowser(messages)?.step.failed;
    waits.current = false;
    if (!taken && (now || stuck === true)) say(threadId, t('browserLive.handedBack'));
  }, [busy, messages, seq, t, taken, threadId]);
  return null;
}
