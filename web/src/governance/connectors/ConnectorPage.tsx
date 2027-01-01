import { useCallback, useEffect, useRef, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../../admin/useAdmin';
import { McpAuthorizationPanel } from '../McpAuthorizationPanel';
import { WhatsAppConnect } from '../WhatsAppConnect';
import { BoardStateView, boardStatus } from '../governanceView';
import { isWhatsAppServer, setMcpServerEnabled, type McpServerRow } from '../mcpApi';
import { headerNameOf } from '../remoteHeaders';
import { ConnectorDetails } from './ConnectorDetails';
import { ConnectorTools } from './ConnectorTools';
import { connectorView, isOff, stateLabelKey, STATE_LABEL_KEYS } from './connectorView';
import { useConnectorAccount, useConnectorProbe, useConnectors } from './useConnectors';
import { HttpError } from '@/api/json';
import { PressRow, SettingsCard, SwitchRow, TextRow } from '@/settings/SettingsRows';
import { Item, ItemContent, ItemMedia } from '@/components/ui/item';
import { cn } from '@/lib/utils';

// The page of one connector: what it is and how it stands, whether Aura can use it, the person's
// account where it has one, what Aura asks first and does alone, and the technical details, closed.

interface ConnectorPageProps {
  readonly name: string;
  /** Back to the list; `gone` says that the connector is no longer there. */
  readonly onLeave: (gone?: boolean) => void;
}

export function ConnectorPage({ name, onLeave }: ConnectorPageProps) {
  const connectors = useConnectors(true, true);
  const server = connectors.data?.find((row) => row.name === name);
  // The person's own "Togli" takes the row away too, and is not news to them.
  const removing = useRef(false);
  const left = useRef(false);
  const [removed, setRemoved] = useState(false);
  // Judged on a list read for this page: one cached before the connector was added lacks it.
  const gone =
    connectors.data !== undefined &&
    server === undefined &&
    connectors.isFetchedAfterMount &&
    !connectors.isFetching &&
    !connectors.isError;
  // Leaving waits for the page's parts to be taken down: an editor still standing would ask about
  // text typed for a connector that no longer exists, and hold the way back.
  const leaving = removed || gone;
  useEffect(() => {
    if (!leaving || left.current) return;
    left.current = true;
    // Also when the list is read before the removal answers: the part that asked is gone with
    // the row, and nothing else would lead back.
    onLeave(!removing.current);
  }, [leaving, onLeave]);

  if (server === undefined || removed) {
    return (
      <BoardStateView
        status={boardStatus({
          isLoading: true,
          isError: connectors.isError,
          error: connectors.error,
          isEmpty: false,
        })}
        emptyHeading=""
        emptyBody=""
        onRetry={() => {
          void connectors.refetch();
        }}
      >
        {null}
      </BoardStateView>
    );
  }
  // Keyed by server: the page holds per-server state (an authorization flow, an open editor) that
  // must start over, or it acts on the previous server.
  return (
    <Connector
      key={server.name}
      server={server}
      onRemoving={(next) => {
        removing.current = next;
      }}
      onRemoved={() => {
        setRemoved(true);
      }}
    />
  );
}

function Connector({
  server,
  onRemoving,
  onRemoved,
}: {
  readonly server: McpServerRow;
  readonly onRemoving: (removing: boolean) => void;
  readonly onRemoved: () => void;
}) {
  const { t, i18n } = useTranslation();
  const { isAdmin } = useCapabilities();
  const queryClient = useQueryClient();
  const view = connectorView(server, i18n.language);
  const off = isOff(server);
  const probe = useConnectorProbe(server.name, true);
  const account = useConnectorAccount(server.name, !off);
  const [accountProblem, setAccountProblem] = useState('');
  const [switchProblem, setSwitchProblem] = useState('');
  const [editing, setEditing] = useState(false);
  const details = useRef<HTMLDetailsElement>(null);
  const [offerSlot, setOfferSlot] = useState<HTMLDivElement | null>(null);

  // A look that finds no such connector: the list is what says it is gone.
  const lost = probe.error instanceof HttpError && probe.error.status === 404;
  useEffect(() => {
    if (lost) void queryClient.invalidateQueries({ queryKey: ['governance', 'mcp', 'list'] });
  }, [lost, queryClient]);

  // While a look is on its way its last answer is old news: never "Da collegare" beside an
  // account that has just been linked. A starting connector is looked at every few seconds, and
  // stays "Si sta avviando" meanwhile.
  const checking = (probe.isFetching && probe.data?.state !== 'starting') || lost;
  const label = checking
    ? 'governance.mcp.status.checking'
    : stateLabelKey(probe.data, probe.isError);
  // What the last look found, kept while the next is on its way: a consent under way must not
  // lose its part of the page.
  const wanted = probe.data?.state === 'sign_in';
  const refused = !checking && wanted;
  const working = probe.data?.state === 'ready' || probe.data?.state === 'connected';
  const whatsapp = isWhatsAppServer(server);
  // A server that is sent a key in a header may take an account too, and does not say which of the
  // two it wanted.
  const keyed = server.envKeys.some(({ key }) => headerNameOf(key) !== null);
  const keyRefused = refused && !whatsapp && (keyed || account.data?.supported === false);

  const onAccountProblem = useCallback((reason: string) => {
    setAccountProblem(reason);
  }, []);

  return (
    <>
      <SettingsCard>
        <Item>
          <ItemMedia>
            <view.icon aria-hidden="true" />
          </ItemMedia>
          <ItemContent>
            {view.about === '' ? null : <p className="wrap-anywhere">{view.about}</p>}
            <p
              role="status"
              className={cn(
                'text-[0.9rem]',
                label === STATE_LABEL_KEYS.error ? 'text-danger' : 'text-text-faint',
              )}
            >
              {t(label)}
            </p>
          </ItemContent>
        </Item>
        {isAdmin ? <UseSwitch server={server} onProblem={setSwitchProblem} /> : null}
      </SettingsCard>

      {whatsapp ? <WhatsAppConnect /> : null}
      {!whatsapp && !off ? (
        <McpAuthorizationPanel
          serverName={server.name}
          needed={wanted}
          refused={refused}
          offerIn={offerSlot}
          onProblem={onAccountProblem}
        />
      ) : null}
      {keyRefused ? (
        <SettingsCard>
          <TextRow>{t('governance.mcp.key.refused')}</TextRow>
          {isAdmin ? (
            <PressRow
              label={t('governance.mcp.key.change')}
              onPress={() => {
                if (details.current !== null) details.current.open = true;
                setEditing(true);
              }}
            />
          ) : null}
        </SettingsCard>
      ) : null}

      <ConnectorTools
        server={server.name}
        answeredAt={!checking && working ? probe.dataUpdatedAt : undefined}
      />

      <ConnectorDetails
        server={server}
        title={view.name}
        probe={probe.data}
        accountReason={account.data?.reason ?? ''}
        problems={[switchProblem, accountProblem]}
        editing={editing}
        onEditing={setEditing}
        detailsRef={details}
        offerRef={setOfferSlot}
        onRemoving={onRemoving}
        onRemoved={onRemoved}
      />
    </>
  );
}

/** "Aura può usarlo": it moves at once, and goes back with the reason when refused. */
function UseSwitch({
  server,
  onProblem,
}: {
  readonly server: McpServerRow;
  readonly onProblem: (reason: string) => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  // Set in the press itself, so a second tap finds the switch already waiting.
  const [wanted, setWanted] = useState<boolean>();
  const toggle = useMutation({
    mutationFn: (next: boolean) => setMcpServerEnabled(server.name, next),
    onError: (error) => {
      onProblem(error instanceof HttpError ? error.reason : error.message);
    },
    onSettled: async () => {
      void queryClient.invalidateQueries({ queryKey: ['governance', 'mcp', 'probe'] });
      await queryClient.invalidateQueries({ queryKey: ['governance', 'mcp', 'list'] });
      setWanted(undefined);
    },
  });
  // Nothing the cockpit can write lifts a block.
  const blocked = server.startupState === 'blocked' || server.trust === 'blocked';
  const refused = toggle.error instanceof HttpError && toggle.error.status === 403;

  return (
    <SwitchRow
      label={t('governance.mcp.use.label')}
      {...(blocked ? { hint: t('governance.mcp.use.blocked') } : {})}
      checked={wanted ?? (!isOff(server) && !blocked)}
      busy={wanted !== undefined}
      disabled={blocked}
      error={
        toggle.isError ? t(`governance.mcp.use.${refused ? 'forbidden' : 'failed'}`) : undefined
      }
      onChange={(next) => {
        setWanted(next);
        onProblem('');
        toggle.mutate(next);
      }}
    />
  );
}
