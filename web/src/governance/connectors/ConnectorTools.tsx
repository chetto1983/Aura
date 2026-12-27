import { useTranslation } from 'react-i18next';
import { toolName } from './connectorView';
import { useConnectorTools } from './useConnectors';
import {
  CardAlert,
  DetailsRow,
  PressRow,
  SettingsCard,
  TextRow,
  ValueRow,
} from '@/settings/SettingsRows';

// What Aura asks first about a connector, what she does alone and what the person has forbidden, as
// the gateway answers. It is shown, never asked for permission: the gateway decides again at every
// call.

const COPY = 'governance.mcp.tools.';
const CARDS = [
  ['asks', 'asks'],
  ['runs', 'alone'],
  ['forbidden', 'forbidden'],
] as const;

export function ConnectorTools({
  server,
  answeredAt,
}: {
  readonly server: string;
  /** When the last look found the connector working. */
  readonly answeredAt: number | undefined;
}) {
  const { t } = useTranslation();
  const { data, isError, isFetching, isFetchedAfterMount, refetch } = useConnectorTools(
    server,
    answeredAt,
  );

  // A list read on an earlier visit is not shown: a rule may have changed since.
  if (!isFetchedAfterMount) {
    return (
      <SettingsCard>
        <TextRow>{t('governance.loading')}</TextRow>
      </SettingsCard>
    );
  }
  if (isError || data === undefined) {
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
  if (data.length === 0) {
    return (
      <SettingsCard>
        <TextRow>{t(`${COPY}none`)}</TextRow>
      </SettingsCard>
    );
  }

  return CARDS.map(([answer, name]) => {
    const tools = data.filter((tool) => tool.answer === answer);
    if (tools.length === 0 && answer !== 'asks') return null;
    return (
      <SettingsCard key={answer}>
        {tools.length === 0 ? (
          <ValueRow label={t(`${COPY}${name}`)} value={t(`${COPY}asksNothing`)} />
        ) : (
          <DetailsRow label={t(`${COPY}${name}`)} value={tools.length}>
            {tools.map((tool) => (
              <TextRow key={tool.name}>
                <span className="wrap-anywhere">{toolName(tool)}</span>
              </TextRow>
            ))}
          </DetailsRow>
        )}
      </SettingsCard>
    );
  });
}
