import { useQuery } from '@tanstack/react-query';
import { authulaPostHeaders, fetchAuthulaConfig } from '../auth/authConfig';

// The security section talks to Authula's own /auth/totp/* routes, never to Aura's /api: the key
// and the backup codes go from Authula to this page's state and nowhere else.

/** A refused `/auth/*` request; status 0 when it never reached Authula. */
export class AuthRequestError extends Error {
  constructor(readonly status: number) {
    super(`auth request failed (${String(status)})`);
    this.name = 'AuthRequestError';
  }
}

export interface TotpEnrollment {
  readonly totpUri: string;
  readonly backupCodes: readonly string[];
}

/** Whether the deployment signs in through Authula; false while unknown. */
export function useAuthulaProvider(): boolean {
  // A failed config read comes back as null, not as an error, so a finite staleTime is what lets
  // a transient failure recover on the next mount instead of hiding the pane until reload (focus
  // refetches nothing: refetchOnWindowFocus is off app-wide).
  const query = useQuery({
    queryKey: ['auth', 'config'],
    queryFn: fetchAuthulaConfig,
    retry: false,
    staleTime: 60_000,
  });
  return query.data != null;
}

/** POSTs JSON to an Authula route (`path` under its base path) with the CSRF header. */
export async function authPost(path: string, body: unknown): Promise<Response> {
  const config = await fetchAuthulaConfig();
  const headers = config === null ? null : authulaPostHeaders(config);
  if (config === null || headers === null) throw new AuthRequestError(0);
  return fetch(`${config.basePath}${path}`, {
    method: 'POST',
    credentials: 'same-origin',
    headers,
    body: JSON.stringify(body),
  });
}

async function postOrThrow(path: string, body: unknown): Promise<Response> {
  let res: Response;
  try {
    res = await authPost(path, body);
  } catch (err) {
    throw err instanceof AuthRequestError ? err : new AuthRequestError(0);
  }
  if (!res.ok) throw new AuthRequestError(res.status);
  return res;
}

async function jsonFields(res: Response): Promise<Record<string, unknown>> {
  const raw: unknown = await res.json().catch(() => null);
  return raw !== null && typeof raw === 'object' ? (raw as Record<string, unknown>) : {};
}

function backupCodesOf(value: unknown): string[] {
  if (!Array.isArray(value) || !value.every((code): code is string => typeof code === 'string')) {
    throw new AuthRequestError(0);
  }
  return value;
}

export async function enableTotp(): Promise<TotpEnrollment> {
  const { totp_uri: totpUri, backup_codes: codes } = await jsonFields(
    await postOrThrow('/totp/enable', {}),
  );
  if (typeof totpUri !== 'string') throw new AuthRequestError(0);
  return { totpUri, backupCodes: backupCodesOf(codes) };
}

export async function verifyTotp(code: string): Promise<void> {
  await postOrThrow('/totp/verify', { code, trust_device: false });
}

/** A new set of backup codes; Authula replaces the old set, which stops working. */
export async function regenerateBackupCodes(): Promise<string[]> {
  const { backup_codes: codes } = await jsonFields(
    await postOrThrow('/totp/generate-backup-codes', {}),
  );
  return backupCodesOf(codes);
}

export async function disableTotp(): Promise<void> {
  await postOrThrow('/totp/disable', {});
}

/** The base32 key of an `otpauth://` URI, for apps that cannot scan; empty when absent. */
export function totpSecret(totpUri: string): string {
  try {
    return new URL(totpUri).searchParams.get('secret') ?? '';
  } catch {
    return '';
  }
}
