import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { McpEnvChip } from './governanceApi';
import { initialRows, newRow, type EnvRow } from './envRows';
import { EnvFormFooter, EnvValueInput, RemoveButton } from './envFields';
import { envSaveError, useEnvSave } from './useEnvSave';
import {
  BEARER_KEY,
  classifyRemoteKey,
  headerKey,
  headerNameOf,
  isValidHeaderName,
} from './remoteHeaders';
import { Badge } from '@/components/ui/badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';

// McpRemoteAuthForm: a remote server's credentials named the way its vendor documents them. A
// remote server has no process environment, so the env rows it stores are shown as what Aura
// sends: HTTP headers, a Bearer token, and the OAuth settings under "Advanced". A row it never
// sends (GOOGLE_MAPS_API_KEY on the lab VM, 2026-12-13) shows as not sent, with delete only. The
// storage, the redaction and the four-state merge are McpEnvEditForm's (envRows.ts): an existing
// row keeps its stored key verbatim, because renaming it would store the placeholder in place of
// the secret.

const OAUTH_KEY = /^MCP_OAUTH_[A-Z0-9_]+$/;

export interface McpRemoteAuthFormProps {
  readonly serverName: string;
  readonly envKeys: readonly McpEnvChip[];
  readonly onSaved?: (preservedSecret: boolean) => void;
  readonly onClose: () => void;
}

function withBearerRow(rows: EnvRow[]): EnvRow[] {
  return rows.some((row) => row.key === BEARER_KEY) ? rows : [...rows, newRow(BEARER_KEY)];
}

export function McpRemoteAuthForm({
  serverName,
  envKeys,
  onSaved,
  onClose,
}: McpRemoteAuthFormProps) {
  const { t } = useTranslation();
  const headingId = useId();
  const [rows, setRows] = useState<EnvRow[]>(() => withBearerRow(initialRows(envKeys, [])));
  const { mutation, save } = useEnvSave(serverName, onSaved, onClose);

  const [newHeader, setNewHeader] = useState('');
  const headerName = newHeader.trim();
  const headerTaken = rows.some(
    (row) => headerNameOf(row.key)?.toLowerCase() === headerName.toLowerCase(),
  );
  let headerError: string | null = null;
  if (headerName !== '' && !isValidHeaderName(headerName)) {
    headerError = t('governance.mcp.remote.headerInvalid');
  } else if (headerTaken) {
    headerError = t('governance.mcp.remote.headerDuplicate');
  }
  const canAddHeader = headerName !== '' && headerError === null;

  const [newOauth, setNewOauth] = useState('');
  const oauthKey = newOauth.trim().toUpperCase();
  const canAddOauth = OAUTH_KEY.test(oauthKey) && !rows.some((row) => row.key === oauthKey);

  function setRowValue(key: string, value: string) {
    setRows((prev) => prev.map((row) => (row.key === key ? { ...row, value } : row)));
  }

  function removeRow(key: string) {
    setRows((prev) => withBearerRow(prev.filter((row) => row.key !== key)));
  }

  function addHeader() {
    if (!canAddHeader) return;
    setRows((prev) => [...prev, newRow(headerKey(headerName))]);
    setNewHeader('');
  }

  function addOauth() {
    if (!canAddOauth) return;
    setRows((prev) => [...prev, newRow(oauthKey)]);
    setNewOauth('');
  }

  const ofClass = (cls: string) => rows.filter((row) => classifyRemoteKey(row.key) === cls);
  const bearer = rows.find((row) => row.key === BEARER_KEY);
  const field = (row: EnvRow, label: string) => (
    <RowField
      key={row.key}
      row={row}
      label={label}
      fieldId={`remote-${serverName}-${row.key}`}
      onChange={(value) => {
        setRowValue(row.key, value);
      }}
      onRemove={
        row.present || row.key !== BEARER_KEY
          ? () => {
              removeRow(row.key);
            }
          : undefined
      }
    />
  );
  const headerId = `remote-${serverName}-new-header`;
  const oauthId = `remote-${serverName}-new-oauth`;

  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-5">
      <h4
        id={headingId}
        className="text-[13px] font-semibold uppercase tracking-wide text-text-muted"
      >
        {t('governance.mcp.remote.headersHeading')}
      </h4>

      <ul className="flex flex-col gap-3">
        {ofClass('header').map((row) => field(row, headerNameOf(row.key) ?? row.key))}
        {ofClass('ignored').map((row) => (
          <li key={row.key} className="flex items-center justify-between gap-2">
            <span className="break-all font-mono text-[13px] text-text-muted line-through">
              {row.key}
            </span>
            <span className="flex items-center gap-1">
              <Badge variant="warning" className="text-[13px]">
                {t('governance.mcp.remote.notSent')}
              </Badge>
              <RemoveButton
                label={t('governance.mcp.env.removeKey', { key: row.key })}
                onClick={() => {
                  removeRow(row.key);
                }}
              />
            </span>
          </li>
        ))}
      </ul>

      <div className="flex flex-col gap-1">
        <div className="flex flex-wrap items-end gap-2">
          <span className="flex min-w-[220px] flex-1 flex-col gap-1">
            <Label htmlFor={headerId} className="text-[13px] font-semibold text-text-muted">
              {t('governance.mcp.remote.headerName')}
            </Label>
            <Input
              id={headerId}
              dir="ltr"
              value={newHeader}
              placeholder="X-Api-Key"
              aria-describedby={headerError === null ? undefined : `${headerId}-error`}
              onChange={(event) => {
                setNewHeader(event.target.value);
              }}
              onKeyDown={(event) => {
                if (event.key !== 'Enter') return;
                event.preventDefault();
                addHeader();
              }}
              className="font-mono text-[13px]"
            />
          </span>
          <Button type="button" variant="outline" disabled={!canAddHeader} onClick={addHeader}>
            {t('governance.mcp.remote.addHeader')}
          </Button>
        </div>
        {headerError === null ? null : (
          <span id={`${headerId}-error`} className="text-[13px] text-danger">
            {headerError}
          </span>
        )}
      </div>

      {bearer === undefined ? null : (
        <ul className="flex flex-col gap-3">
          {field(bearer, t('governance.mcp.remote.bearerHeading'))}
        </ul>
      )}

      <details className="flex flex-col gap-3 rounded-sm border border-border px-3 py-2">
        <summary className="cursor-pointer text-[13px] font-semibold text-text-muted">
          {t('governance.mcp.remote.oauthHeading')}
        </summary>
        <ul className="mt-3 flex flex-col gap-3">
          {ofClass('oauth').map((row) => field(row, row.key))}
        </ul>
        <div className="mt-3 flex flex-wrap items-end gap-2">
          <span className="flex min-w-[220px] flex-1 flex-col gap-1">
            <Label htmlFor={oauthId} className="text-[13px] font-semibold text-text-muted">
              {t('governance.mcp.env.addKeyLabel')}
            </Label>
            <Input
              id={oauthId}
              dir="ltr"
              value={newOauth}
              placeholder="MCP_OAUTH_CLIENT_ID"
              onChange={(event) => {
                setNewOauth(event.target.value);
              }}
              className="font-mono text-[13px]"
            />
          </span>
          <Button type="button" variant="outline" disabled={!canAddOauth} onClick={addOauth}>
            {t('governance.mcp.env.addKey')}
          </Button>
        </div>
      </details>

      <EnvFormFooter
        error={mutation.isError ? envSaveError(mutation.error, t) : null}
        pending={mutation.isPending}
        onSave={() => {
          save(rows);
        }}
        onClose={onClose}
      />
    </section>
  );
}

interface RowFieldProps {
  readonly row: EnvRow;
  readonly label: string;
  readonly fieldId: string;
  readonly onChange: (value: string) => void;
  readonly onRemove: (() => void) | undefined;
}

function RowField({ row, label, fieldId, onChange, onRemove }: RowFieldProps) {
  const { t } = useTranslation();
  const stored = row.secret && row.present;
  return (
    <li className="flex flex-col gap-1">
      <span className="flex items-center justify-between gap-2">
        <Label
          htmlFor={fieldId}
          className="break-all font-mono text-[13px] font-semibold text-text"
        >
          {label}
        </Label>
        {onRemove === undefined ? null : (
          <RemoveButton
            label={t('governance.mcp.env.removeKey', { key: label })}
            onClick={onRemove}
          />
        )}
      </span>
      <EnvValueInput
        secret={row.secret}
        showLabel={t('secret.show', { label })}
        hideLabel={t('secret.hide', { label })}
        id={fieldId}
        type="text"
        value={row.value}
        onChange={(event) => {
          onChange(event.target.value);
        }}
        placeholder={row.present ? undefined : '-'}
        aria-describedby={stored ? `${fieldId}-hint` : undefined}
        className="font-mono text-[13px]"
      />
      {/* Nothing is stored for a row typed in this form until the save. */}
      {stored ? (
        <span id={`${fieldId}-hint`} className="text-[13px] text-text-muted">
          {t('governance.mcp.env.secretHint')}
        </span>
      ) : null}
    </li>
  );
}
