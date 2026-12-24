import { useState } from 'react';
import { Pencil, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { McpEnvEditForm } from './McpEnvEditForm';
import { McpRemoteAuthForm } from './McpRemoteAuthForm';
import { headerNameOf } from './remoteHeaders';
import { McpLifecycleCluster } from './McpLifecycleCluster';
import { McpAuthorizationPanel } from './McpAuthorizationPanel';
import { WhatsAppConnect } from './WhatsAppConnect';
import { isWhatsAppServer, type McpProbeResult, type McpServerRow } from './mcpApi';
import { stateLabelKey } from './connectors/connectorView';
import { Button } from '@/components/ui/button';

// McpServerDetail — the detail pane for a selected MCP server (the NodeInspector <dl>/<dt>/<dd>
// idiom, NodeInspector.tsx:72-98). It renders the static row fields (trust/runtime/startup/auth)
// as React-escaped text, the redacted env-KEY chips (value NEVER in the DOM — T-28-03-01), and
// the LIVE probe outcome (doctor detail + tool count) once the per-row probe resolves. Every
// data-shaped value (env key, content hash, probe detail) is mono so it reads as data, not prose.
// The close button restores focus to the originating row (the BoardLayout focus-restore wiring).

export interface McpServerDetailProps {
  readonly server: McpServerRow;
  readonly probe: McpProbeResult | undefined;
  readonly probeLoading: boolean;
  readonly onClose: () => void;
}

/** Off, unlinked and asleep connectors answer without being dialled. */
function dialled(probe: McpProbeResult): boolean {
  return probe.detail !== '' || probe.ok || (probe.err ?? '') !== '';
}

function Field({ label, value }: { readonly label: string; readonly value: string }) {
  return (
    <div className="flex flex-col">
      <dt className="text-[13px] font-semibold text-text-muted">{label}</dt>
      <dd className="break-words text-[15.5px] text-text">{value}</dd>
    </div>
  );
}

export function McpServerDetail({ server, probe, probeLoading, onClose }: McpServerDetailProps) {
  const { t } = useTranslation();
  const none = t('governance.mcp.detail.none');
  const [editingEnv, setEditingEnv] = useState(false);
  const [secretPreserved, setSecretPreserved] = useState(false);
  // A remote server sends its env only as HTTP headers, a Bearer token and the OAuth settings.
  const remote = server.runtime === 'remote_http';
  const EnvForm = remote ? McpRemoteAuthForm : McpEnvEditForm;

  return (
    <div className="flex h-full min-h-0 flex-col gap-4 overflow-y-auto p-4">
      <header className="flex items-start justify-between gap-2">
        {/* Backend-supplied name — React-escaped text, mono (it is an identifier). */}
        <h3 className="break-words font-display text-[20px] font-semibold text-text">
          {server.name}
        </h3>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          onClick={onClose}
          aria-label={t('governance.closeAria')}
          className="text-text-muted hover:text-text"
        >
          <X data-icon aria-hidden="true" className="size-4" />
        </Button>
      </header>

      <dl className="flex flex-col gap-3">
        <Field label={t('governance.mcp.detail.source')} value={server.source || none} />
        <Field label={t('governance.mcp.detail.trust')} value={server.trust} />
        <Field label={t('governance.mcp.detail.riskPolicy')} value={server.riskPolicy || none} />
        <Field label={t('governance.mcp.detail.runtime')} value={server.runtime} />
        <Field label={t('governance.mcp.detail.startup')} value={server.startupState} />
        <Field label={t('governance.mcp.detail.authStatus')} value={server.authStatus} />
        <Field
          label={t('governance.mcp.detail.profiles')}
          value={server.profiles.length > 0 ? server.profiles.join(', ') : none}
        />
      </dl>

      {/* Lifecycle cluster — enable/disable + trust-approve + remove (inline, not a kebab). */}
      <McpLifecycleCluster server={server} onRemoved={onClose} />

      {/* Per-identity authorization. It renders nothing until the server answers, and one
          muted line for a server that takes no flow, so it never adds noise to the local
          servers that are the majority of this board. */}
      <McpAuthorizationPanel serverName={server.name} />

      {/* Cockpit "Connect" — the WhatsApp device-linking section, only for the WhatsApp server. */}
      {isWhatsAppServer(server) ? <WhatsAppConnect /> : null}

      {editingEnv ? (
        <EnvForm
          serverName={server.name}
          envKeys={server.envKeys}
          onSaved={(preserved) => {
            setSecretPreserved(preserved);
          }}
          onClose={() => {
            setEditingEnv(false);
          }}
        />
      ) : (
        <section className="flex flex-col gap-1">
          <div className="flex items-center justify-between gap-2">
            <h4 className="text-[13px] font-semibold uppercase tracking-wide text-text-muted">
              {t('governance.mcp.detail.envKeys')}
            </h4>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setSecretPreserved(false);
                setEditingEnv(true);
              }}
            >
              <Pencil data-icon aria-hidden="true" className="size-4" />
              {t('governance.mcp.detail.editEnv')}
            </Button>
          </div>
          {secretPreserved ? (
            <p role="status" className="text-[13px] text-success">
              {t('governance.mcp.env.secretPreserved')}
            </p>
          ) : null}
          {server.envKeys.length > 0 ? (
            <ul className="flex flex-wrap gap-1">
              {server.envKeys.map((chip) => (
                <li
                  key={chip.key}
                  className="flex items-center gap-1 rounded-sm bg-surface-3 px-2 py-1 font-mono text-[13px] text-text-muted"
                >
                  {/* The KEY name (React-escaped); the VALUE never reaches the DOM. */}
                  <span className="break-all text-text">
                    {remote ? (headerNameOf(chip.key) ?? chip.key) : chip.key}
                  </span>
                  {chip.redacted ? (
                    <span className="text-text-muted">· {t('governance.mcp.redacted')}</span>
                  ) : null}
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-[15.5px] text-text-muted">{t('governance.mcp.detail.noEnvKeys')}</p>
          )}
        </section>
      )}

      {/* Live probe outcome. A look that dialled nothing has only its state to tell. */}
      <section className="flex flex-col gap-1">
        <h4 className="text-[13px] font-semibold uppercase tracking-wide text-text-muted">
          {t('governance.mcp.detail.probeDetail')}
        </h4>
        {probeLoading ? (
          <p role="status" className="text-[15.5px] text-warning">
            {t('governance.mcp.status.checking')}
          </p>
        ) : probe !== undefined && !dialled(probe) ? (
          <p role="status" className="text-[15.5px] text-text-muted">
            {t(stateLabelKey(probe, false))}
          </p>
        ) : probe !== undefined ? (
          <dl className="flex flex-col gap-2">
            <div className="flex flex-col">
              <dt className="text-[13px] font-semibold text-text-muted">
                {t('governance.mcp.detail.toolCount')}
              </dt>
              <dd className="text-[15.5px] text-text">{probe.tool_count}</dd>
            </div>
            <div className="flex flex-col">
              <dt className="text-[13px] font-semibold text-text-muted">
                {t('governance.mcp.detail.probeDetail')}
              </dt>
              <dd
                className={`break-words font-mono text-[13px] tabular-nums ${probe.ok ? 'text-success' : 'text-danger'}`}
              >
                {probe.detail}
              </dd>
            </div>
            {probe.err !== undefined && probe.err !== '' ? (
              <div className="flex flex-col">
                <dt className="text-[13px] font-semibold text-text-muted">
                  {t('governance.mcp.detail.lastError')}
                </dt>
                <dd className="break-words font-mono text-[13px] text-danger">{probe.err}</dd>
              </div>
            ) : null}
            {/* Fail-soft per-row probe warning — this row only; the board keeps rendering. */}
            {!probe.ok ? (
              <p role="note" className="text-[13px] text-warning">
                {t('governance.mcp.lifecycle.probeWarning')}
              </p>
            ) : null}
          </dl>
        ) : null}
      </section>

      {server.lastError !== undefined && server.lastError !== '' ? (
        <section className="flex flex-col gap-1">
          <h4 className="text-[13px] font-semibold uppercase tracking-wide text-text-muted">
            {t('governance.mcp.detail.lastError')}
          </h4>
          <p className="break-words font-mono text-[13px] text-danger">{server.lastError}</p>
        </section>
      ) : null}
    </div>
  );
}
