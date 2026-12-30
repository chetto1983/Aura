import { useQuery } from '@tanstack/react-query';
import { ACTIVITY_KEY, fetchActivity } from './activityApi';

const REFRESH_MS = 10_000;

/**
 * The panel's data, which Aura's figure reads too: refreshed every ten seconds while the page is
 * visible and when the window returns, so a job started on another device shows.
 */
export function useActivity() {
  return useQuery({
    queryKey: [ACTIVITY_KEY],
    queryFn: fetchActivity,
    refetchInterval: REFRESH_MS,
    // Without it every reader that appears asks again.
    staleTime: REFRESH_MS,
    refetchOnWindowFocus: true,
    retry: false,
  });
}
