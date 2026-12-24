import { useId, useMemo, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Plus } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ariaInvalid } from '../a11y/aria';
import { HttpError } from '../api/json';
import { Spinner } from '../components/Spinner';
import { useUnsavedGuard } from '../shell/area/useUnsavedGuard';
import { installMcpServer, type McpInstallRequest } from './mcpApi';
import { ADD_CONNECTOR, useConnectors } from './connectors/useConnectors';
import { CardBlock, ChoiceRows, SettingsCard, TechnicalDetailsCard } from '@/settings/SettingsRows';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { PHONE_FIELD_TEXT } from '@/settings/fieldClasses';

// McpInstallPanel (MCPW-01): the page that adds a connector, a program to run or a web address.
// Built-in recipe installation remains available through the CLI/API. The technical details hold
// a read-only preview, the CLI equivalent and where it is written, BEFORE save (MCPW-01 AC), and
// the server's reason for a refusal. A taken name is an inline field error and no request fires.

/** Where an installed server lands, shown in the preview before save. It was a filesystem
 * path, which only meant anything to somebody with a shell inside the container; the
 * registry is a Postgres table now (migration 0101). The install response confirms it. */
const DEFAULT_DESTINATION = 'postgres: aura.mcp_server';

// 'remote' is a streamable-HTTP server reached by URL — the shape every hosted connector
// takes (Slack, Notion, Linear). The install request has carried `url`/`type` since the
// write layer landed; only this panel could not express it, which made a hosted connector
// unaddable from the cockpit however well the rest of the flow worked.
type Mode = 'custom' | 'remote';

type Runtime = 'local' | 'box';

// parseInitTimeout mirrors mcp.ManagedRuntime.InitTimeoutSec's bounds: empty is the 30 s
// default, otherwise a whole number of seconds from 1 to 600. NaN marks an invalid entry.
function parseInitTimeout(raw: string): number | undefined {
  const trimmed = raw.trim();
  if (trimmed === '') return undefined;
  const value = Number(trimmed);
  return Number.isInteger(value) && value >= 1 && value <= 600 ? value : Number.NaN;
}

export interface McpInstallPanelProps {
  /** The existing server names — a name collision blocks Install with an inline error. */
  readonly existingNames: readonly string[];
  readonly onClose: () => void;
}

/** The page itself: the names it refuses are those taken, and the one its own address takes. */
export function AddConnectorPage({ onClose }: { readonly onClose: () => void }) {
  const connectors = useConnectors();
  const rows = connectors.data ?? [];
  return (
    <McpInstallPanel
      existingNames={[ADD_CONNECTOR, ...rows.map(({ name }) => name)]}
      onClose={onClose}
    />
  );
}

export function McpInstallPanel({ existingNames, onClose }: McpInstallPanelProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const nameId = useId();
  const [discarded, setDiscarded] = useState(false);

  const [mode, setMode] = useState<Mode>('custom');
  const [name, setName] = useState('');
  const [command, setCommand] = useState('');
  const [args, setArgs] = useState<string[]>(['']);
  const [url, setUrl] = useState('');
  const [runtime, setRuntime] = useState<Runtime>('local');
  const [initTimeout, setInitTimeout] = useState('');
  const initTimeoutSec = runtime === 'box' ? parseInitTimeout(initTimeout) : undefined;
  const runtimeFlags =
    runtime === 'box'
      ? ` --box${initTimeoutSec !== undefined && !Number.isNaN(initTimeoutSec) ? ` --init-timeout ${String(initTimeoutSec)}` : ''}`
      : '';

  const existing = useMemo(() => new Set(existingNames), [existingNames]);

  const effectiveName = name.trim();
  const duplicate = effectiveName !== '' && existing.has(effectiveName);

  // The board refreshes however the install ends: a failure can still have saved the row (the
  // server stores it before mounting, and a proxy may stop waiting on the mount), and a board
  // that never showed it answered the next install of that name with a 409.
  const mutation = useMutation({
    mutationFn: (req: McpInstallRequest) => installMcpServer(req),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['governance', 'mcp'] });
    },
  });

  const typed = [name, command, url, initTimeout, ...args].some((text) => text.trim() !== '');
  const done = discarded || mutation.isSuccess;
  const guard = useUnsavedGuard(
    typed && !done,
    { isPending: mutation.isPending, isError: mutation.isError, unsent: false },
    undefined,
    done ? onClose : undefined,
  );

  const cliEquivalent =
    mode === 'remote'
      ? `aura mcp add ${effectiveName || '<name>'} --url ${url.trim() || '<url>'}`
      : `aura mcp add ${effectiveName || '<name>'}${runtimeFlags}${
          command.trim() !== ''
            ? ` -- ${[command.trim(), ...args.map((a) => a.trim()).filter((a) => a !== '')].join(' ')}`
            : ''
        }`;

  function buildRequest(): McpInstallRequest {
    if (mode === 'remote') {
      return { name: effectiveName, url: url.trim(), type: 'streamable_http' };
    }
    return {
      name: effectiveName,
      command: command.trim(),
      args: args.map((a) => a.trim()).filter((a) => a !== ''),
      ...(runtime === 'box' ? { runtime } : {}),
      ...(initTimeoutSec !== undefined ? { initTimeoutSec } : {}),
    };
  }

  const canInstall =
    effectiveName !== '' &&
    !duplicate &&
    !mutation.isPending &&
    (mode === 'remote' ? isHTTPSURL(url) : command.trim() !== '' && !Number.isNaN(initTimeoutSec));

  function submit() {
    if (!canInstall) return;
    mutation.mutate(buildRequest());
  }

  // A 409 is worded by name, because `existingNames` goes stale whenever another session or the
  // CLI installs one. Any other refusal is said in our words here, and in the server's, which is
  // the only thing that says what to change, in the technical details.
  const error = mutation.error;
  const reason = error instanceof HttpError ? error.reason : '';
  const failure =
    error instanceof HttpError && error.status === 409
      ? t('governance.mcp.install.duplicateName', { name: effectiveName })
      : t(`governance.mcp.install.${reason === '' ? 'failed' : 'failedSeeDetails'}`);

  return (
    <>
      <SettingsCard>
        <ChoiceRows
          label={t('governance.mcp.install.modeLabel')}
          value={mode}
          options={(['custom', 'remote'] as const).map((value) => ({
            value,
            label: t(`governance.mcp.install.mode.${value}`),
          }))}
          onChange={setMode}
        />
      </SettingsCard>

      <SettingsCard>
        <CardBlock>
          <div className="flex flex-col gap-1">
            <Label htmlFor={nameId} className="text-[0.9rem] font-medium text-text">
              {t('governance.mcp.install.nameLabel')}
            </Label>
            <Input
              id={nameId}
              type="text"
              value={name}
              onChange={(event) => {
                setName(event.target.value);
              }}
              aria-invalid={ariaInvalid(duplicate)}
              aria-describedby={duplicate ? `${nameId}-err` : undefined}
              className={`text-base ${PHONE_FIELD_TEXT}`}
            />
            {duplicate ? (
              <p id={`${nameId}-err`} role="alert" className="text-[0.9rem] text-danger">
                {t('governance.mcp.install.duplicateName', { name: effectiveName })}
              </p>
            ) : null}
          </div>
          {mode === 'remote' ? (
            <RemoteFields url={url} onURLChange={setUrl} />
          ) : (
            <CustomFields
              command={command}
              onCommandChange={setCommand}
              args={args}
              onArgsChange={setArgs}
            />
          )}
        </CardBlock>
      </SettingsCard>

      {mode === 'custom' ? (
        <RuntimeFields
          runtime={runtime}
          onRuntimeChange={setRuntime}
          initTimeout={initTimeout}
          onInitTimeoutChange={setInitTimeout}
        />
      ) : null}

      {mutation.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{failure}</AlertDescription>
        </Alert>
      ) : null}

      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          disabled={!canInstall}
          aria-busy={mutation.isPending}
          onClick={submit}
        >
          {mutation.isPending ? <Spinner /> : null}
          {t('governance.mcp.install.submit')}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={mutation.isPending}
          onClick={() => {
            setDiscarded(true);
          }}
        >
          {t('governance.mcp.install.discard')}
        </Button>
        {mutation.isPending ? (
          <p className="text-[0.9rem] text-text-muted">{t('governance.mcp.install.preparing')}</p>
        ) : null}
      </div>

      <TechnicalDetailsCard>
        <CardBlock>
          <span className="text-[0.9rem] text-text-muted">
            {t('governance.mcp.install.cliLabel')}
          </span>
          <code className="font-mono text-[0.9rem] wrap-anywhere text-text">{cliEquivalent}</code>
          <span className="text-[0.9rem] text-text-muted">
            {t('governance.mcp.install.willWriteTo')}
          </span>
          <code className="font-mono text-[0.9rem] wrap-anywhere text-text">
            {DEFAULT_DESTINATION}
          </code>
          {reason === '' ? null : (
            <>
              <span className="text-[0.9rem] text-text-muted">
                {t('governance.mcp.detail.lastProblem')}
              </span>
              <code className="font-mono text-[0.9rem] wrap-anywhere text-danger">{reason}</code>
            </>
          )}
        </CardBlock>
      </TechnicalDetailsCard>
      {guard}
    </>
  );
}

// isHTTPSURL gates the Install button. https only, and not out of pedantry: the URL is
// where an identity's OAuth token will be sent, and a plaintext one hands it to anyone on
// the path. Loopback is exempt because a locally-run server has no path to sit on.
function isHTTPSURL(raw: string): boolean {
  try {
    const parsed = new URL(raw.trim());
    if (parsed.protocol === 'https:') return true;
    return (
      parsed.protocol === 'http:' && ['localhost', '127.0.0.1', '[::1]'].includes(parsed.hostname)
    );
  } catch {
    return false;
  }
}

function RemoteFields({
  url,
  onURLChange,
}: {
  readonly url: string;
  readonly onURLChange: (value: string) => void;
}) {
  const { t } = useTranslation();
  const fieldId = useId();
  const invalid = url.trim() !== '' && !isHTTPSURL(url);
  return (
    <div className="flex flex-col gap-1">
      <Label htmlFor={fieldId} className="text-[0.9rem] font-semibold text-text">
        {t('governance.mcp.install.urlLabel')}
      </Label>
      <Input
        id={fieldId}
        type="url"
        inputMode="url"
        value={url}
        onChange={(event) => {
          onURLChange(event.target.value);
        }}
        placeholder="https://example.com/connect"
        aria-invalid={ariaInvalid(invalid)}
        aria-describedby={invalid ? `${fieldId}-err` : `${fieldId}-hint`}
        className={`min-h-[44px] font-mono text-base ${PHONE_FIELD_TEXT}`}
      />
      {invalid ? (
        <p id={`${fieldId}-err`} role="alert" className="text-[0.9rem] text-danger">
          {t('governance.mcp.install.urlInvalid')}
        </p>
      ) : (
        <p id={`${fieldId}-hint`} className="text-[0.9rem] text-text-muted">
          {t('governance.mcp.install.urlHint')}
        </p>
      )}
    </div>
  );
}

function CustomFields({
  command,
  onCommandChange,
  args,
  onArgsChange,
}: {
  readonly command: string;
  readonly onCommandChange: (next: string) => void;
  readonly args: readonly string[];
  readonly onArgsChange: (next: string[]) => void;
}) {
  const { t } = useTranslation();
  const commandId = useId();
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-1">
        <Label htmlFor={commandId} className="text-[0.9rem] font-semibold text-text">
          {t('governance.mcp.install.commandLabel')}
        </Label>
        <Input
          id={commandId}
          type="text"
          value={command}
          onChange={(event) => {
            onCommandChange(event.target.value);
          }}
          className={`min-h-[44px] font-mono text-base ${PHONE_FIELD_TEXT}`}
          aria-describedby={`${commandId}-hint`}
        />
        <p id={`${commandId}-hint`} className="text-[0.9rem] text-text-muted">
          {t('governance.mcp.install.commandHint')}
        </p>
      </div>
      <div className="flex flex-col gap-1">
        <span className="text-[0.9rem] font-semibold text-text">
          {t('governance.mcp.install.argsLabel')}
        </span>
        {args.map((arg, index) => (
          <Input
            key={`arg-${String(index)}`}
            type="text"
            aria-label={t('governance.mcp.install.argAria', { index: index + 1 })}
            value={arg}
            onChange={(event) => {
              const next = [...args];
              next[index] = event.target.value;
              onArgsChange(next);
            }}
            className={`min-h-[44px] font-mono text-base ${PHONE_FIELD_TEXT}`}
          />
        ))}
        <Button
          type="button"
          variant="outline"
          onClick={() => {
            onArgsChange([...args, '']);
          }}
          className="self-start"
        >
          <Plus data-icon aria-hidden="true" className="size-4" />
          {t('governance.mcp.install.addArg')}
        </Button>
      </div>
    </div>
  );
}

interface RuntimeFieldsProps {
  readonly runtime: Runtime;
  readonly onRuntimeChange: (next: Runtime) => void;
  readonly initTimeout: string;
  readonly onInitTimeoutChange: (next: string) => void;
}

function RuntimeFields({
  runtime,
  onRuntimeChange,
  initTimeout,
  onInitTimeoutChange,
}: RuntimeFieldsProps) {
  const { t } = useTranslation();
  const timeoutId = useId();
  const invalid = Number.isNaN(parseInitTimeout(initTimeout));
  return (
    <SettingsCard
      title={t('governance.mcp.install.runtimeLabel')}
      hint={t(`governance.mcp.install.runtimeHint.${runtime}`)}
    >
      <ChoiceRows
        label={t('governance.mcp.install.runtimeLabel')}
        value={runtime}
        options={(['local', 'box'] as const).map((value) => ({
          value,
          label: t(`governance.mcp.install.runtime.${value}`),
        }))}
        onChange={onRuntimeChange}
      />
      {runtime === 'box' ? (
        <CardBlock>
          <Label htmlFor={timeoutId} className="text-[0.9rem] font-semibold text-text">
            {t('governance.mcp.install.initTimeoutLabel')}
          </Label>
          <Input
            id={timeoutId}
            type="text"
            inputMode="numeric"
            value={initTimeout}
            onChange={(event) => {
              onInitTimeoutChange(event.target.value);
            }}
            placeholder="30"
            aria-invalid={ariaInvalid(invalid)}
            aria-describedby={`${timeoutId}-${invalid ? 'err' : 'hint'}`}
            className={`min-h-[44px] font-mono text-base ${PHONE_FIELD_TEXT}`}
          />
          {invalid ? (
            <p id={`${timeoutId}-err`} role="alert" className="text-[0.9rem] text-danger">
              {t('governance.mcp.install.initTimeoutInvalid')}
            </p>
          ) : (
            <p id={`${timeoutId}-hint`} className="text-[0.9rem] text-text-muted">
              {t('governance.mcp.install.initTimeoutHint')}
            </p>
          )}
        </CardBlock>
      ) : null}
    </SettingsCard>
  );
}
