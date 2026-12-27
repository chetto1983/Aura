import { useTranslation } from 'react-i18next';
import type { ConnectorTool } from '../mcpApi';
import { toolName } from './connectorView';
import { useConnectorTools } from './useConnectors';
import { CardAlert, DetailsRow, PressRow, SettingsCard, TextRow } from '@/settings/SettingsRows';

// What Aura does alone with a connector, what she asks first and what the person has forbidden, as
// the gateway answers. It is shown, never asked for permission: the gateway decides again at every
// call.

const COPY = 'governance.mcp.tools.';

function Tools({ tools }: { readonly tools: readonly ConnectorTool[] }) {
  return tools.map((tool) => (
    <TextRow key={tool.name}>
      <span className="wrap-anywhere">{toolName(tool)}</span>
    </TextRow>
  ));
}

export function ConnectorTools({ server }: { readonly server: string }) {
  const { t } = useTranslation();
  const { data, isError, isFetching, refetch } = useConnectorTools(server);

  // Also over a list read before: a rule may have changed since, and it can no longer be told.
  if (isError) {
    return (
      <SettingsCard>
        <CardAlert>{t(`${COPY}failed`)}</CardAlert>
        <PressRow
          label={t('governance.retry')}
          busy={isFetching}
          onPress={() => {
            void refetch();
          }}
        />
      </SettingsCard>
    );
  }
  if (data === undefined || data.length === 0) {
    return (
      <SettingsCard>
        <TextRow>{t(data === undefined ? 'governance.loading' : `${COPY}none`)}</TextRow>
      </SettingsCard>
    );
  }

  const asks = data.filter((tool) => tool.answer === 'asks');
  const alone = data.filter((tool) => tool.answer === 'runs');
  const forbidden = data.filter((tool) => tool.answer === 'forbidden');
  return (
    <>
      <SettingsCard title={t(`${COPY}asks`)}>
        {asks.length === 0 ? <TextRow>{t(`${COPY}asksNothing`)}</TextRow> : <Tools tools={asks} />}
      </SettingsCard>
      {alone.length === 0 ? null : (
        <SettingsCard>
          <DetailsRow label={t(`${COPY}alone`)} value={alone.length}>
            <Tools tools={alone} />
          </DetailsRow>
        </SettingsCard>
      )}
      {forbidden.length === 0 ? null : (
        <SettingsCard title={t(`${COPY}forbidden`)}>
          <Tools tools={forbidden} />
        </SettingsCard>
      )}
    </>
  );
}
