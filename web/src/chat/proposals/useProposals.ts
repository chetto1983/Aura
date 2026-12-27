import { useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { HttpError } from '../../api/json';
import { fetchProposals, leaveProposal, PROPOSALS_KEY, type Proposal } from './proposalsApi';

// How long the page waits before it settles on the starters.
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

/** The proposals of one opening of the empty chat, asked for once. */
export function useProposals(threadId: string) {
  const queryClient = useQueryClient();
  const queryKey = [PROPOSALS_KEY, threadId];
  const query = useQuery({
    queryKey,
    queryFn: () => promptly(fetchProposals()),
    // Nothing is kept for the next opening, and nothing asks again within this one.
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  });
  const [leaving, setLeaving] = useState(false);
  const busy = useRef(false);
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
    try {
      await leaveProposal(id);
      return onScreen.current;
    } catch (error) {
      // 404: started or set aside on another device, so the list on screen is old.
      if (error instanceof HttpError && error.status === 404) await query.refetch();
      else console.warn('proposals: leave failed', error);
      return false;
    } finally {
      busy.current = false;
      setLeaving(false);
    }
  }

  async function setAside(id: string) {
    if (!(await leave(id))) return;
    queryClient.setQueryData<readonly Proposal[]>(queryKey, (items) =>
      items?.filter((item) => item.id !== id),
    );
  }

  return {
    // undefined while waiting, null when the answer did not come in time or at all.
    items: query.isError ? null : query.data,
    leaving,
    leave,
    setAside,
  };
}
