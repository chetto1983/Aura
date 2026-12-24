import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { HttpError } from '../api/json';
import { useUnsavedGuard } from '../shell/area/useUnsavedGuard';
import { setMcpServerEnv } from './mcpApi';
import { preservedSecret, submittedEnv, type EnvRow } from './envRows';

// The save the two env forms (McpEnvEditForm, McpRemoteAuthForm) share, and the sentence a
// refused save shows.

const draftOf = (rows: readonly EnvRow[]) =>
  rows.map((row) => `${row.key}=${row.value}`).join('\n');

/** The save of a form's rows, and the question before what was typed in it is lost. `typed` is
 * what stands in the fields that add a row. */
export function useEnvSave(
  serverName: string,
  rows: readonly EnvRow[],
  typed: string,
  onSaved: ((preservedSecret: boolean) => void) | undefined,
  onClose: () => void,
) {
  const queryClient = useQueryClient();
  const [initial] = useState(() => draftOf(rows));
  const mutation = useMutation({
    mutationFn: (vars: { readonly env: readonly string[]; readonly preserved: boolean }) =>
      setMcpServerEnv(serverName, vars.env).then(() => vars.preserved),
    // However it ends: a refusal for a connector that is gone must be noticed too.
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['governance', 'mcp'] });
    },
  });
  const done = mutation.isSuccess;
  const guard = useUnsavedGuard(
    !done && (draftOf(rows) !== initial || typed.trim() !== ''),
    {
      isPending: mutation.isPending,
      isError: mutation.isError,
      unsent:
        mutation.isPending && mutation.variables.env.join('\n') !== submittedEnv(rows).join('\n'),
    },
    undefined,
    // From the page, not from the answer: a form left while its save was on the way does nothing.
    done
      ? () => {
          onSaved?.(mutation.data);
          onClose();
        }
      : undefined,
  );
  const save = () => {
    mutation.mutate({ env: submittedEnv(rows), preserved: preservedSecret(rows) });
  };
  return { mutation, save, guard };
}

/** A key a remote server never sends is named in the cockpit's language (the server's sentence
 * is English, for the CLI and the model); any other refusal shows the server's own sentence. */
export function envSaveError(error: unknown, t: TFunction): string {
  if (!(error instanceof HttpError)) return t('governance.error');
  const body = error.body as { code?: unknown; key?: unknown } | null;
  if (body?.code === 'remote_env_ignored' && typeof body.key === 'string') {
    return t('governance.mcp.remote.ignored', { key: body.key });
  }
  return error.reason !== '' ? error.reason : t('governance.error');
}
