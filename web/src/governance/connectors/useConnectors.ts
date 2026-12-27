import { useEffect, useRef } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { fetchConnectorTools, fetchMcpServers, probeMcpServer } from '../mcpApi';
import { fetchMcpAuthorization } from '../mcpAuthApi';
import { connectorView } from './connectorView';

/** The page that adds a connector, as an item of the connectors' page. */
export const ADD_CONNECTOR = '+';

// The keys every write of a connector invalidates, by their ['governance', 'mcp'] root.

// A connector's own page reads again on the way back to the tab: a consent is given, and a
// connector removed, in other tabs too.
const AGAIN = { refetchOnWindowFocus: 'always' } as const;

export function useConnectors(enabled = true, own = false) {
  return useQuery({
    queryKey: ['governance', 'mcp', 'list'],
    queryFn: fetchMcpServers,
    retry: false,
    enabled,
    ...(own ? { ...AGAIN, refetchOnMount: 'always' as const } : {}),
  });
}

const STARTING_LOOK_MS = 3000;

/** One look at one connector, which starts no box. Only its own page asks again, and only while
 * the connector is starting: Aura mounts it after a consent is over, and says so to nobody. */
export function useConnectorProbe(name: string, own = false) {
  return useQuery({
    queryKey: ['governance', 'mcp', 'probe', name],
    queryFn: () => probeMcpServer(name),
    retry: false,
    staleTime: 30_000,
    refetchInterval: (query) =>
      own && query.state.data?.state === 'starting' ? STARTING_LOOK_MS : false,
    ...(own ? { ...AGAIN, refetchOnMount: 'always' as const } : {}),
  });
}

/** What Aura does with a connector's tools. Under the look's key: what changes the one (the switch,
 * an account linked, a key) can change the other, and is already told there.
 *
 * `answeredAt` is when the last look found the connector working. Its tools can be mounted after
 * the list was read (they are, after a consent), so an empty list is read once more for that look. */
export function useConnectorTools(name: string, answeredAt: number | undefined) {
  const query = useQuery({
    queryKey: ['governance', 'mcp', 'probe', name, 'tools'],
    queryFn: () => fetchConnectorTools(name),
    retry: false,
    refetchOnMount: 'always',
    ...AGAIN,
  });
  const { data, isFetching, refetch } = query;
  const empty = data?.length === 0 && !isFetching;
  const readFor = useRef<number>(undefined);
  useEffect(() => {
    if (!empty || answeredAt === undefined || readFor.current === answeredAt) return;
    readFor.current = answeredAt;
    void refetch();
  }, [empty, answeredAt, refetch]);
  return query;
}

/** What is known of the person's account on a connector. */
export function useConnectorAccount(name: string, enabled = true) {
  return useQuery({
    queryKey: ['mcp-authorization', name],
    queryFn: () => fetchMcpAuthorization(name),
    enabled,
    ...AGAIN,
  });
}

/** A look at the connector again, each time what was last read of its account changes: the state
 * would otherwise stay as it was before the consent, or the phone, came or went. */
export function useLookAgainOn(name: string | undefined, account: string | undefined) {
  const queryClient = useQueryClient();
  const seen = useRef(account);
  useEffect(() => {
    const before = seen.current;
    seen.current = account;
    if (before === undefined || account === undefined || before === account) return;
    void queryClient.invalidateQueries({
      queryKey: ['governance', 'mcp', 'probe', ...(name === undefined ? [] : [name])],
    });
  }, [account, name, queryClient]);
}

/** What the bar calls the page of one thing: the connector's name from the list, its registered
 * name until the list has it. Undefined off the connectors' pages, where nothing is asked. */
export function useConnectorTitle(page: string | undefined, item: string | undefined) {
  const { t, i18n } = useTranslation();
  const onConnector = page === 'mcp' && item !== undefined;
  const connectors = useConnectors(onConnector && item !== ADD_CONNECTOR);
  if (!onConnector) return undefined;
  if (item === ADD_CONNECTOR) return t('governance.mcp.add');
  const row = connectors.data?.find(({ name }) => name === item);
  return row === undefined ? item : connectorView(row, i18n.language).name;
}
