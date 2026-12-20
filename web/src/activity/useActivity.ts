import { useQuery } from '@tanstack/react-query';
import { ACTIVITY_KEY, fetchActivity } from './activityApi';

const REFRESH_MS = 60_000;

/** The panel's data: read while it is open, refreshed each minute and when the window returns. */
export function useActivity(open: boolean) {
  return useQuery({
    queryKey: [ACTIVITY_KEY],
    queryFn: fetchActivity,
    enabled: open,
    refetchInterval: open ? REFRESH_MS : false,
    refetchOnWindowFocus: true,
    retry: false,
  });
}
