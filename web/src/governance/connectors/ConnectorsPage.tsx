import { useState } from 'react';
import { Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../../admin/useAdmin';
import { LinkRow, SettingsCard } from '../../settings/SettingsRows';
import { rowId } from '../../shell/area/areaPages';
import { usePhoneShell } from '../../shell/breakpoints';
import { BoardStateView, boardStatus } from '../governanceView';
import type { McpServerRow } from '../mcpApi';
import { connectorView, isOff, stateLabelKey, STATE_LABEL_KEYS } from './connectorView';
import { ADD_CONNECTOR, useConnectorProbe, useConnectors } from './useConnectors';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';

// The connectors: those in use and, for the administrator, those to add, each a row with its drawing,
// name and state. The set is the installation's; the account on each is the person's own.

interface ConnectorsPageProps {
  /** The connector whose page was just left is no longer there. */
  readonly gone?: boolean;
  /** Opens a connector's page by its registered name, or the page that adds one. */
  readonly onOpen: (item: string) => void;
}

export function ConnectorsPage({ gone = false, onOpen }: ConnectorsPageProps) {
  const { t, i18n } = useTranslation();
  const { isAdmin } = useCapabilities();
  const [query, setQuery] = useState('');
  const connectors = useConnectors();
  const rows = (connectors.data ?? []).filter((row) => isAdmin || !isOff(row));
  const status = boardStatus({
    isLoading: connectors.isLoading,
    isError: connectors.isError,
    error: connectors.error,
    isEmpty: rows.length === 0,
  });

  const wanted = query.trim().toLocaleLowerCase(i18n.language);
  const found = rows
    .map((row) => ({ row, view: connectorView(row, i18n.language) }))
    .filter(({ row, view }) =>
      [view.name, view.about, row.name].some((text) =>
        text.toLocaleLowerCase(i18n.language).includes(wanted),
      ),
    )
    .sort((a, b) => a.view.name.localeCompare(b.view.name, i18n.language));
  const sections = [
    { title: t('governance.mcp.active'), rows: found.filter(({ row }) => !isOff(row)) },
    { title: t('governance.mcp.toAdd'), rows: found.filter(({ row }) => isOff(row)) },
  ].filter((section) => section.rows.length > 0);

  return (
    <>
      {gone ? (
        <p role="status" className="px-3 text-base text-text">
          {t('governance.mcp.gone')}
        </p>
      ) : null}
      <div className="flex flex-wrap items-center gap-2">
        <Input
          type="search"
          value={query}
          onChange={(event) => {
            setQuery(event.target.value);
          }}
          placeholder={t('governance.mcp.search')}
          aria-label={t('governance.mcp.search')}
          className="min-w-0 flex-[1_1_12rem] text-base"
        />
        {isAdmin ? (
          <Button
            id={rowId('governance', `mcp/${ADD_CONNECTOR}`)}
            type="button"
            className="min-h-[44px]"
            onClick={() => {
              onOpen(ADD_CONNECTOR);
            }}
          >
            <Plus data-icon="inline-start" aria-hidden="true" focusable="false" />
            {t('governance.mcp.add')}
          </Button>
        ) : null}
      </div>

      <BoardStateView
        status={status}
        emptyHeading={t('governance.mcp.emptyHeading')}
        emptyBody={t(`governance.mcp.${isAdmin ? 'emptyBody' : 'emptyBodyMember'}`)}
        onRetry={() => {
          void connectors.refetch();
        }}
      >
        {sections.length === 0 ? (
          <p role="status" className="px-3 text-base text-text-muted">
            {t('governance.mcp.nothingFound')}
          </p>
        ) : (
          sections.map((section) => (
            <SettingsCard key={section.title} title={section.title}>
              {section.rows.map(({ row }) => (
                <ConnectorRow key={row.name} row={row} onOpen={onOpen} />
              ))}
            </SettingsCard>
          ))
        )}
      </BoardStateView>
    </>
  );
}

// Each row looks on its own, so one that hangs or fails holds back no other.
function ConnectorRow({
  row,
  onOpen,
}: Pick<ConnectorsPageProps, 'onOpen'> & { readonly row: McpServerRow }) {
  const { t, i18n } = useTranslation();
  const probe = useConnectorProbe(row.name);
  const view = connectorView(row, i18n.language);
  // On a phone the state takes the second line, or a long one would squeeze the name.
  const phone = usePhoneShell();
  const label = stateLabelKey(probe.data, probe.isError);
  const state = (
    <span className={label === STATE_LABEL_KEYS.error ? 'text-danger' : undefined}>{t(label)}</span>
  );
  return (
    <LinkRow
      id={rowId('governance', `mcp/${row.name}`)}
      icon={view.icon}
      label={view.name}
      longLabel
      {...(phone ? { hint: t(label) } : { value: state })}
      onOpen={() => {
        onOpen(row.name);
      }}
    />
  );
}
