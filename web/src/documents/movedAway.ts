import { useEffect, useMemo } from 'react';
import { skipToken, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { refreshDocuments } from './documentQueries';
import {
  documentsBase,
  documentsQuery,
  EMPTY_FILTER,
  FILTER_FIELDS,
  type DocumentRow,
  type DocumentsAnswer,
  type DocumentsFilter,
  type Facets,
} from './documentsApi';
import { valuesFor } from './documentsModel';
import type { TrashedDocument } from './trashApi';
import { getJSON } from '@/api/json';

// The server lists a paper moved to the trash until the ingest has dropped its row, some seconds
// later. Until then the page takes it out of every list and count itself.

/** The keys asked about in one request: a page of the list, and half of what the server takes. */
const GROUP = 100;

const movedKey = (identity: string) => ['documents-moved', identity];
const NONE: readonly string[] = [];

/** movedKeys are the files moved to the trash that the server may still list. */
export function movedKeys(client: QueryClient, identity: string): readonly string[] {
  return client.getQueryData<readonly string[]>(movedKey(identity)) ?? NONE;
}

export function hideMoved(client: QueryClient, identity: string, docs: readonly TrashedDocument[]) {
  client.setQueryData<readonly string[]>(movedKey(identity), (held = NONE) => [
    ...new Set([...held, ...docs.map((doc) => doc.original_key)]),
  ]);
}

/** showAgain is for a file restored, or one the server no longer lists. */
export function showAgain(client: QueryClient, identity: string, keys: readonly string[]) {
  client.setQueryData<readonly string[]>(movedKey(identity), (held = NONE) =>
    held.filter((key) => !keys.includes(key)),
  );
}

/** listed reads which of these files a filter still admits. */
async function listed(filter: DocumentsFilter, keys: readonly string[], signal?: AbortSignal) {
  const rows: DocumentRow[] = [];
  for (let from = 0; from < keys.length; from += GROUP) {
    const query = new URLSearchParams(
      documentsQuery(filter, { sort: '', offset: 0, limit: GROUP }),
    );
    keys.slice(from, from + GROUP).forEach((key) => {
      query.append('source_key', key);
    });
    query.set('counts', 'none');
    const url = `${documentsBase}?${query.toString()}`;
    rows.push(...(await getJSON<{ rows: readonly DocumentRow[] }>(url, signal)).rows);
  }
  return rows;
}

function without(facets: Facets, gone: readonly DocumentRow[]): Facets {
  const next = Object.fromEntries(
    Object.entries(facets).map(([field, counts]) => [field, { ...counts }]),
  );
  const take = (field: string, value: string) => {
    const counts = next[field];
    if (counts?.[value]) counts[value] -= 1;
  };
  for (const row of gone) {
    for (const field of FILTER_FIELDS) {
      const held = valuesFor(row, field);
      if (held.length === 0) take('unassigned', field);
      for (const value of held) take(field, value.value_key);
    }
  }
  return next;
}

/** withoutMoved takes the moved files out of a list's answer: its rows, its total and its counts. */
export async function withoutMoved<T extends Partial<DocumentsAnswer>>(
  client: QueryClient,
  identity: string,
  filter: DocumentsFilter,
  answer: T,
  signal?: AbortSignal,
): Promise<T> {
  const keys = movedKeys(client, identity);
  if (keys.length === 0) return answer;
  const counted = answer.total !== undefined;
  const gone = counted ? await listed(filter, keys, signal) : [];
  return {
    ...answer,
    ...(answer.rows && { rows: answer.rows.filter((row) => !keys.includes(row.source_key)) }),
    ...(counted && { total: Math.max(0, (answer.total ?? 0) - gone.length) }),
    ...(answer.facets && { facets: without(answer.facets, gone) }),
  };
}

/** useMoved is the files to leave out of what is already on the page. */
export function useMoved(identity: string): ReadonlySet<string> {
  const { data } = useQuery<readonly string[]>({
    queryKey: movedKey(identity),
    queryFn: skipToken,
    gcTime: Infinity,
  });
  return useMemo(() => new Set(data ?? NONE), [data]);
}

/** useMovedWatch forgets each moved file once the server no longer lists it, and reads again. */
export function useMovedWatch(identity: string) {
  const client = useQueryClient();
  const keys = [...useMoved(identity)];
  const { data } = useQuery({
    queryKey: ['documents', identity, 'moved', keys],
    enabled: !!identity && keys.length > 0,
    queryFn: async ({ signal }) => {
      const rows = await listed({ ...EMPTY_FILTER, fileType: 'all' }, keys, signal);
      const still = new Set(rows.map((row) => row.source_key));
      return keys.filter((key) => !still.has(key));
    },
    refetchInterval: 3000,
    retry: false,
  });
  useEffect(() => {
    if (!data?.length) return;
    showAgain(client, identity, data);
    void refreshDocuments(client, identity);
  }, [data, client, identity]);
}
