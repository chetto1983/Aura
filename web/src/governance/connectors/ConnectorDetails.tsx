import { useEffect, useRef, useState, type Ref } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../../admin/useAdmin';
import { McpEnvEditForm } from '../McpEnvEditForm';
import { McpRemoteAuthForm } from '../McpRemoteAuthForm';
import { headerNameOf } from '../remoteHeaders';
import { removeMcpServer, type McpProbeResult, type McpServerRow } from '../mcpApi';
import { HttpError } from '@/api/json';
import { CardBlock, PressRow, TechnicalDetailsCard, ValueRow } from '@/settings/SettingsRows';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

// "Dettagli tecnici" of a connector: the only place its raw fields, its keys, the server's own
// words and "Togli" are shown. A key's value never reaches this page.

interface ConnectorDetailsProps {
  readonly server: McpServerRow;
  /** What the connector is called, for the question before it is removed. */
  readonly title: string;
  readonly probe: McpProbeResult | undefined;
  /** Why there is no account to link, in the server's words. */
  readonly accountReason: string;
  /** What was refused or failed, in the server's words. */
  readonly problems: readonly string[];
  readonly editing: boolean;
  readonly onEditing: (editing: boolean) => void;
  readonly detailsRef: Ref<HTMLDetailsElement>;
  /** Where the account's offer is drawn, when the account has no part of its own on the page. */
  readonly offerRef: Ref<HTMLDivElement>;
  /** The removal is on its way (or failed): the row's going is then the person's own doing. */
  readonly onRemoving: (removing: boolean) => void;
  readonly onRemoved: () => void;
}

/** Off, unlinked and asleep connectors answer without being dialled. */
function dialled(probe: McpProbeResult): boolean {
  return probe.detail !== '' || probe.ok || (probe.err ?? '') !== '';
}

function Words({ label, text }: { readonly label: string; readonly text: string }) {
  return (
    <CardBlock>
      <span className="text-[0.9rem] text-text-muted">{label}</span>
      <code className="font-mono text-[0.9rem] wrap-anywhere text-text">{text}</code>
    </CardBlock>
  );
}

export function ConnectorDetails({
  server,
  title,
  probe,
  accountReason,
  problems,
  editing,
  onEditing,
  detailsRef,
  offerRef,
  onRemoving,
  onRemoved,
}: ConnectorDetailsProps) {
  const { t } = useTranslation();
  const { isAdmin } = useCapabilities();
  const none = t('governance.mcp.detail.none');
  const fields = [
    ['registered', server.name],
    ['source', server.source],
    ['trust', server.trust],
    ['riskPolicy', server.riskPolicy],
    ['runtime', server.runtime],
    ['startup', server.startupState],
    ['authStatus', server.authStatus],
    ['profiles', server.profiles.join(', ')],
  ] as const;
  const look = probe !== undefined && dialled(probe) ? probe : undefined;
  const said = [
    ['account', accountReason],
    ['probeDetail', look?.detail],
    ['probeError', look?.err],
    ['lastError', server.lastError],
    ['lastProblem', problems.filter((text) => text !== '').join(' · ')],
  ] as const;

  return (
    <TechnicalDetailsCard detailsRef={detailsRef}>
      {fields.map(([key, value]) => (
        <ValueRow
          key={key}
          label={t(`governance.mcp.detail.${key}`)}
          value={<span className="wrap-anywhere">{value === '' ? none : value}</span>}
        />
      ))}
      {look === undefined ? null : (
        <ValueRow label={t('governance.mcp.detail.toolCount')} value={look.tool_count} />
      )}
      {said.map(([key, text]) =>
        text === undefined || text === '' ? null : (
          <Words key={key} label={t(`governance.mcp.detail.${key}`)} text={text} />
        ),
      )}
      <div ref={offerRef} className="empty:hidden" />
      {/* The keys and the connector are the installation's. */}
      {isAdmin ? <Keys server={server} editing={editing} onEditing={onEditing} /> : null}
      {isAdmin && server.removable ? (
        <Remove name={server.name} title={title} onRemoving={onRemoving} onRemoved={onRemoved} />
      ) : null}
    </TechnicalDetailsCard>
  );
}

function Keys({
  server,
  editing,
  onEditing,
}: Pick<ConnectorDetailsProps, 'server' | 'editing' | 'onEditing'>) {
  const { t } = useTranslation();
  const [secretPreserved, setSecretPreserved] = useState(false);
  const form = useRef<HTMLDivElement>(null);
  // A remote server sends its env only as HTTP headers, a Bearer token and the OAuth settings.
  const remote = server.runtime === 'remote_http';
  const EnvForm = remote ? McpRemoteAuthForm : McpEnvEditForm;

  // The editor may be asked for from the top of the page.
  useEffect(() => {
    // jsdom, unlike a browser, has no scrollIntoView.
    if (editing && typeof form.current?.scrollIntoView === 'function') {
      form.current.scrollIntoView({ block: 'nearest' });
    }
  }, [editing]);

  if (editing) {
    return (
      <div ref={form} className="px-4 py-3">
        <EnvForm
          serverName={server.name}
          envKeys={server.envKeys}
          onSaved={setSecretPreserved}
          onClose={() => {
            onEditing(false);
          }}
        />
      </div>
    );
  }
  return (
    <CardBlock>
      <span className="text-[0.9rem] text-text-muted">{t('governance.mcp.detail.envKeys')}</span>
      {secretPreserved ? (
        <p role="status" className="text-[0.9rem] text-success">
          {t('governance.mcp.env.secretPreserved')}
        </p>
      ) : null}
      {server.envKeys.length > 0 ? (
        <ul className="flex flex-wrap gap-1">
          {server.envKeys.map((chip) => (
            <li
              key={chip.key}
              className="flex items-center gap-1 rounded-sm bg-surface-3 px-2 py-1 font-mono text-[0.9rem] text-text-muted"
            >
              {/* The KEY name (React-escaped); the VALUE never reaches the DOM. */}
              <span className="wrap-anywhere text-text">
                {remote ? (headerNameOf(chip.key) ?? chip.key) : chip.key}
              </span>
              {chip.redacted ? <span>· {t('governance.mcp.redacted')}</span> : null}
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-base text-text-muted">{t('governance.mcp.detail.noEnvKeys')}</p>
      )}
      <Button
        type="button"
        variant="outline"
        className="self-start"
        onClick={() => {
          setSecretPreserved(false);
          onEditing(true);
        }}
      >
        {t('governance.mcp.detail.editEnv')}
      </Button>
    </CardBlock>
  );
}

function Remove({
  name,
  title,
  onRemoving,
  onRemoved,
}: {
  readonly name: string;
  readonly title: string;
  readonly onRemoving: (removing: boolean) => void;
  readonly onRemoved: () => void;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [asking, setAsking] = useState(false);
  const remove = useMutation({
    mutationFn: () => removeMcpServer(name),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['governance', 'mcp'] });
    },
  });
  const reason = remove.error instanceof HttpError ? remove.error.reason : '';

  return (
    <>
      <PressRow
        label={t('governance.mcp.remove.action')}
        tone="danger"
        onPress={() => {
          remove.reset();
          setAsking(true);
        }}
      />
      {reason === '' ? null : (
        <Words label={t('governance.mcp.detail.lastProblem')} text={reason} />
      )}
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        role="alertdialog"
        title={t('governance.mcp.remove.title', { name: title })}
        description={t('governance.mcp.remove.body')}
        cancelLabel={t('governance.mcp.remove.keep')}
        confirmLabel={t('governance.mcp.remove.action')}
        confirmPending={remove.isPending}
        onConfirm={() => {
          onRemoving(true);
          remove.mutate(undefined, {
            onSuccess: onRemoved,
            onError: () => {
              onRemoving(false);
            },
          });
        }}
      >
        {remove.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{t('governance.mcp.remove.failed')}</AlertDescription>
          </Alert>
        ) : null}
      </ConfirmDialog>
    </>
  );
}
