import { useQuery } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { fetchMcpServers, probeMcpServer } from '../mcpApi';
import { connectorView } from './connectorView';

/** The page that adds a connector, as an item of the connectors' page. */
export const ADD_CONNECTOR = '+';

// The keys every write of a connector invalidates, by their ['governance', 'mcp'] root.

export function useConnectors(enabled = true) {
  return useQuery({
    queryKey: ['governance', 'mcp', 'list'],
    queryFn: fetchMcpServers,
    retry: false,
    enabled,
  });
}

/** One look at one connector, which starts no box. Nothing polls it. */
export function useConnectorProbe(name: string, enabled = true) {
  return useQuery({
    queryKey: ['governance', 'mcp', 'probe', name],
    queryFn: () => probeMcpServer(name),
    retry: false,
    staleTime: 30_000,
    enabled,
  });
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
