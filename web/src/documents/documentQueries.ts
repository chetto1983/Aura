import type { QueryClient } from '@tanstack/react-query';

/** refreshDocuments reads the person's documents again and, with them, the lists that name what they
 * hold: a paper that arrives or is filled may bring a new name, and a change may take one away. */
export function refreshDocuments(client: QueryClient, identity: string | undefined) {
  return Promise.all([
    client.invalidateQueries({ queryKey: ['documents', identity] }),
    client.invalidateQueries({
      predicate: ({ queryKey }) => queryKey[0] === 'documents-labels' && queryKey[2] === identity,
    }),
  ]);
}
