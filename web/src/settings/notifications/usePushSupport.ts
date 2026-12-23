import { useQuery } from '@tanstack/react-query';
import { fetchPushKey } from './pushApi';
import { readPushSupport, type PushSupport } from './pushDevice';

// What this browser can do about notifications, as one query: the switch in Settings and the offer
// in the chat read and write the same answer.

export const PUSH_SUPPORT_KEY = ['settings', 'push'] as const;

/** Null on a server that sends no notifications. */
async function readHere(): Promise<PushSupport | null> {
  return (await fetchPushKey()) === null ? null : readPushSupport();
}

interface PushSupportOptions {
  readonly enabled?: boolean;
  /** False while a press is under way: a read would not know of it yet. */
  readonly refetchOnWindowFocus: boolean;
}

export function usePushSupport(options: PushSupportOptions) {
  // The person may come back from the browser's settings, or sign in after somebody else: the state
  // is read again each time, and the last one is kept only while something shows it.
  return useQuery({
    queryKey: PUSH_SUPPORT_KEY,
    queryFn: readHere,
    retry: false,
    gcTime: 0,
    ...options,
  });
}
