import { useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { HttpError } from '../../api/json';
import { fetchProposals, leaveProposal, PROPOSALS_KEY, type Offered } from './proposalsApi';

// How long an empty chat waits before it settles on the starters.
const WAIT_MS = 1000;

// The read goes on: the server has an opening to record. Its late answer is only not shown.
function promptly<T>(read: Promise<T>): Promise<T> {
  const late = new Promise<never>((_, reject) => {
    setTimeout(() => {
      reject(new Error('proposals: too slow'));
    }, WAIT_MS);
  });
  return Promise.race([read, late]);
}

/** The offers of the main chat: asked for when it is opened, and again when the person comes back to
 *  the page. An `empty` chat does not wait long, so that late offers do not push its starters away. */
export function useProposals(ready: boolean, empty: boolean) {
  const queryClient = useQueryClient();
  const queryKey = [PROPOSALS_KEY];
  const query = useQuery({
    queryKey,
    queryFn: () => (empty ? promptly(fetchProposals()) : fetchProposals()),
    // Only then is it known whether the chat is empty.
    enabled: ready,
    // Offline it fails at once instead of waiting for the network.
    retry: false,
    refetchOnWindowFocus: true,
    networkMode: 'always',
  });
  const [leaving, setLeaving] = useState(false);
  const [failed, setFailed] = useState<string>();
  const busy = useRef(false);
  const unanswered = useRef(new Map<string, string>());
  const onScreen = useRef(true);
  useEffect(() => {
    onScreen.current = true;
    return () => {
      onScreen.current = false;
    };
  }, []);

  /** True when the server took it off and the person is still here. */
  async function leave(id: string): Promise<boolean> {
    if (busy.current) return false;
    busy.current = true;
    setLeaving(true);
    setFailed(undefined);
    // A leave whose answer was lost is repeated with its key, and the server repeats the answer. An
    // answer ends the key: the server refuses one that failed for ever, and a 204 repeated would
    // start the same proposal twice.
    const key = unanswered.current.get(id) ?? crypto.randomUUID();
    unanswered.current.set(id, key);
    try {
      await leaveProposal(id, key);
      unanswered.current.delete(id);
      return onScreen.current;
    } catch (error) {
      if (error instanceof HttpError) unanswered.current.delete(id);
      // 404: started or set aside on another device, so the list on screen is old.
      if (error instanceof HttpError && error.status === 404) await query.refetch();
      else {
        console.warn('proposals: leave failed', error);
        setFailed(id);
      }
      return false;
    } finally {
      busy.current = false;
      setLeaving(false);
    }
  }

  function remove(id: string) {
    // A read on its way was asked before the leave, and would bring the row back.
    void queryClient.cancelQueries({ queryKey });
    queryClient.setQueryData<Offered>(queryKey, (offered) =>
      offered === undefined
        ? undefined
        : { ...offered, items: offered.items.filter((item) => item.id !== id) },
    );
  }

  return {
    // undefined while waiting, null when no answer came in time or at all. A later read that fails
    // leaves what the last one brought.
    items: query.data?.items ?? (query.isError ? null : undefined),
    lookedAt: query.data?.lookedAt ?? 0,
    leaving,
    /** The proposal whose last leave failed. */
    failed,
    leave,
    remove,
  };
}
