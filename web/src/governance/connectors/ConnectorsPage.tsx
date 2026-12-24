import { useState } from 'react';
import { Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { LinkRow, SettingsCard } from '../../settings/SettingsRows';
import { rowId } from '../../shell/area/areaPages';
import { usePhoneShell } from '../../shell/breakpoints';
import { BoardStateView, boardStatus } from '../governanceView';
import type { McpServerRow } from '../mcpApi';
import { connectorView, isOff, stateLabelKey, STATE_LABEL_KEYS } from './connectorView';
import { ADD_CONNECTOR, useConnectorProbe, useConnectors } from './useConnectors';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';

// The connectors: those in use and those to add, each a row with its drawing, name and state.

interface ConnectorsPageProps {
  /** Opens a connector's page by its registered name, or the page that adds one. */
  readonly onOpen: (item: string) => void;
}

export function ConnectorsPage({ onOpen }: ConnectorsPageProps) {
  const { t, i18n } = useTranslation();
  const [query, setQuery] = useState('');
  const connectors = useConnectors();
  const rows = connectors.data ?? [];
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
    <div className="h-full min-h-0 overflow-y-auto scrollbar-gutter-stable">
      <div className="mx-auto flex w-full max-w-3xl flex-col gap-5 px-4 pt-3 pb-12 md:px-8 md:pt-7">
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
        </div>

        <BoardStateView
          status={status}
          emptyHeading={t('governance.mcp.emptyHeading')}
          emptyBody={t('governance.mcp.emptyBody')}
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
      </div>
    </div>
  );
}

// Each row looks on its own, so one that hangs or fails holds back no other.
function ConnectorRow({ row, onOpen }: ConnectorsPageProps & { readonly row: McpServerRow }) {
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
