import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { HttpError } from '../api/json';
import { setMcpServerEnv } from './governanceApi';
import { preservedSecret, submittedEnv, type EnvRow } from './envRows';

// The save the two env forms (McpEnvEditForm, McpRemoteAuthForm) share, and the sentence a
// refused save shows.

export function useEnvSave(
  serverName: string,
  onSaved: ((preservedSecret: boolean) => void) | undefined,
  onClose: () => void,
) {
  const queryClient = useQueryClient();
  const mutation = useMutation({
    mutationFn: (vars: { readonly env: readonly string[]; readonly preserved: boolean }) =>
      setMcpServerEnv(serverName, vars.env).then(() => vars.preserved),
    onSuccess: (preserved: boolean) => {
      void queryClient.invalidateQueries({ queryKey: ['governance', 'mcp'] });
      onSaved?.(preserved);
      onClose();
    },
  });
  const save = (rows: readonly EnvRow[]) => {
    mutation.mutate({ env: submittedEnv(rows), preserved: preservedSecret(rows) });
  };
  return { mutation, save };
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
