import { useQueryClient, type QueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';
import { approvalsRead } from '../approvals/useApprovals';
import { pendingDraftsRead } from '../approvals/usePendingMessageDrafts';

// Closes the notices of web/pwa/push-worker.js that no longer hold. The page does it, not another
// push: a browser counts a push that shows nothing against the site.

const WAITING = 'waiting-';

/** Only Aura's own worker is asked: the mail client's has its own scope and its own notices. */
async function closeNotices(stale: (tag: string) => boolean): Promise<void> {
  if (!('serviceWorker' in navigator)) return;
  const worker = await navigator.serviceWorker.getRegistration('/');
  if (worker === undefined || !('getNotifications' in worker)) return;
  for (const notice of await worker.getNotifications()) if (stale(notice.tag)) notice.close();
}

/** `waiting` holds the conversations that still have a card, a question or a draft to answer. */
export function clearStaleNotices(waiting: readonly string[]): Promise<void> {
  return closeNotices(
    (tag) => tag.startsWith(WAITING) && !waiting.includes(tag.slice(WAITING.length)),
  );
}

/** A conversation's finished work (`run-<conversation>`) and reminders (`run-<conversation>-<run>`). */
export function clearRunNotices(conversationID: string): Promise<void> {
  const run = `run-${conversationID}`;
  return closeNotices((tag) => tag === run || tag.startsWith(`${run}-`));
}

/** A notice that stays is only stale: nothing to tell the person, and the next time tries again. */
const leave = () => undefined;

const inFront = () => document.visibilityState === 'visible';

/** The conversations that wait, or null unless both lists were read from `since` on. A page that
 * `returned` gives up the reads on their way; one just started joins those its surfaces began. */
async function readWaiting(
  client: QueryClient,
  since: number,
  returned: boolean,
): Promise<string[] | null> {
  const keys = [approvalsRead.queryKey, pendingDraftsRead.queryKey];
  if (returned) {
    // Begun before: a phone freezes a hidden page halfway through a read.
    await Promise.all(keys.map((queryKey) => client.cancelQueries({ queryKey })));
  }
  const [approvals, drafts] = await Promise.all([
    client.query({ ...approvalsRead, staleTime: 0 }),
    client.query({ ...pendingDraftsRead, staleTime: 0 }),
  ]);
  // A read given up meanwhile resolves with the list it had before.
  if (keys.some((key) => (client.getQueryState(key)?.dataUpdatedAt ?? 0) < since)) return null;
  return [...approvals, ...drafts.filter((draft) => draft.status === 'pending')].map(
    (item) => item.conversation_id,
  );
}

/** When Aura comes in front, closes the notices of what waits no more. Closes those of the finished
 * work and reminders of `shown`, the conversation on screen ('' for none), while the page is in
 * front. */
export function useClearNotices(shown: string) {
  const client = useQueryClient();

  useEffect(() => {
    if (shown === '') return undefined;
    // Only what the person can see is taken as read.
    const clear = () => {
      if (inFront()) clearRunNotices(shown).catch(leave);
    };
    clear();
    document.addEventListener('visibilitychange', clear);
    return () => {
      document.removeEventListener('visibilitychange', clear);
    };
  }, [shown]);

  useEffect(() => {
    if (!('serviceWorker' in navigator)) return undefined;
    let latest = 0;
    const comeInFront = async (returned: boolean) => {
      if (!inFront()) return;
      const turn = ++latest;
      const waiting = await readWaiting(client, Date.now(), returned);
      // Hidden again, or in front again since: that time reads for itself.
      if (waiting === null || turn !== latest || !inFront()) return;
      await clearStaleNotices(waiting);
    };
    const check = () => {
      comeInFront(true).catch(leave);
    };
    comeInFront(false).catch(leave);
    document.addEventListener('visibilitychange', check);
    return () => {
      latest += 1;
      document.removeEventListener('visibilitychange', check);
    };
  }, [client]);
}
