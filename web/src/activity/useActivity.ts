import { useQuery } from '@tanstack/react-query';
import { ACTIVITY_KEY, fetchActivity } from './activityApi';

const REFRESH_MS = 60_000;

/**
 * The panel's data, refreshed each minute and when the window returns. The panel mounts only
 * while it is shown, so the polling stops with it.
 */
export function useActivity() {
  return useQuery({
    queryKey: [ACTIVITY_KEY],
    queryFn: fetchActivity,
    refetchInterval: REFRESH_MS,
    refetchOnWindowFocus: true,
    retry: false,
  });
}
