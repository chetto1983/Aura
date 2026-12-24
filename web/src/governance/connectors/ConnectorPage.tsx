import { useTranslation } from 'react-i18next';
import { BoardStateView, boardStatus } from '../governanceView';
import { McpInstallPanel } from '../McpInstallPanel';
import { McpServerDetail } from '../McpServerDetail';
import { ADD_CONNECTOR, useConnectorProbe, useConnectors } from './useConnectors';

// The page of one connector, or the page that adds one.

interface ConnectorPageProps {
  /** A registered name, or ADD_CONNECTOR. */
  readonly item: string;
  readonly onBack: () => void;
}

export function ConnectorPage({ item, onBack }: ConnectorPageProps) {
  const { t } = useTranslation();
  const connectors = useConnectors();
  const rows = connectors.data ?? [];
  const adding = item === ADD_CONNECTOR;
  const server = adding ? undefined : rows.find(({ name }) => name === item);
  const probe = useConnectorProbe(item, server !== undefined);
  const status = boardStatus({
    isLoading: connectors.isLoading,
    isError: connectors.isError,
    error: connectors.error,
    isEmpty: false,
  });

  return (
    <div className="mx-auto h-full min-h-0 w-full max-w-3xl overflow-y-auto">
      {adding ? (
        // The names it refuses: those taken, and the one this page's own address takes.
        <McpInstallPanel
          existingNames={[ADD_CONNECTOR, ...rows.map(({ name }) => name)]}
          onClose={onBack}
        />
      ) : (
        <BoardStateView
          status={status}
          emptyHeading=""
          emptyBody=""
          onRetry={() => {
            void connectors.refetch();
          }}
        >
          {server === undefined ? (
            <p role="status" className="p-4 text-base text-text-muted">
              {t('governance.mcp.gone')}
            </p>
          ) : (
            // Keyed by server: the page holds per-server state (an authorization flow, an open
            // env form) that must start over, or it acts on the previous server.
            <McpServerDetail
              key={server.name}
              server={server}
              probe={probe.data}
              probeLoading={probe.isLoading}
              onClose={onBack}
            />
          )}
        </BoardStateView>
      )}
    </div>
  );
}
