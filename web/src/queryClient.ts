import { MutationCache, QueryCache, QueryClient } from '@tanstack/react-query';
import { HttpError } from './api/json';

/** The SPA's client. Retries are disabled for the health poll's own queries via per-query options;
 * this default keeps unrelated future queries from hammering a down backend. */
export function createQueryClient(): QueryClient {
  // An administrator turned a module off while this person had its page open: any of its routes
  // says so, and /api/me then takes the page off the list (visibleModes).
  const onError = (error: unknown) => {
    if (error instanceof HttpError && error.reason === 'module_off') {
      void client.invalidateQueries({ queryKey: ['me'] });
    }
  };
  const client = new QueryClient({
    queryCache: new QueryCache({ onError }),
    mutationCache: new MutationCache({ onError }),
    defaultOptions: {
      queries: {
        retry: 1,
        refetchOnWindowFocus: false,
      },
    },
  });
  return client;
}

// One shared client for the SPA.
export const queryClient = createQueryClient();
