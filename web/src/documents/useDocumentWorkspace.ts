import { useEffect, useMemo, useRef } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { refreshDocuments } from './documentQueries';
import { fetchIngestion, fetchViews } from './workspaceApi';

export function useSavedViews(identity: string) {
  return useQuery({
    queryKey: ['documents-views', identity],
    queryFn: ({ signal }) => fetchViews(signal),
    enabled: !!identity,
  });
}

/** useIngestion watches the ingest, and refreshes the documents when it moves on or when the fields of
 * one change: a paper is filled after the ingest has finished with it. */
export function useIngestion(identity: string) {
  const client = useQueryClient();
  const previous = useRef<{ identity: string; signature: string } | null>(null);
  const { data, isError, refetch } = useQuery({
    queryKey: ['documents-ingestion', identity],
    queryFn: ({ signal }) => fetchIngestion(signal),
    enabled: !!identity,
    refetchInterval: 5000,
    retry: false,
  });
  useEffect(() => {
    if (data === undefined) return;
    const signature = JSON.stringify(data);
    const before = previous.current;
    previous.current = { identity, signature };
    if (before?.identity !== identity || before.signature === signature) return;
    void refreshDocuments(client, identity);
    void client.invalidateQueries({ queryKey: ['document', identity] });
    void client.invalidateQueries({ queryKey: ['documents-content', identity] });
  }, [client, identity, data]);
  // Only what the page reads, the same object while it says the same: the poll runs every 5 s.
  return useMemo(() => ({ data: data?.indexing, isError, refetch }), [data, isError, refetch]);
}
