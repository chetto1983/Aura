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
  const query = useQuery({
    queryKey: ['auth', 'config'],
    queryFn: fetchAuthulaConfig,
    retry: false,
    staleTime: Infinity,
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

export async function enableTotp(): Promise<TotpEnrollment> {
  const res = await postOrThrow('/totp/enable', {});
  const raw: unknown = await res.json().catch(() => null);
  const { totp_uri: totpUri, backup_codes: backupCodes } = (raw ?? {}) as Record<string, unknown>;
  if (
    typeof totpUri !== 'string' ||
    !Array.isArray(backupCodes) ||
    !backupCodes.every((code): code is string => typeof code === 'string')
  ) {
    throw new AuthRequestError(0);
  }
  return { totpUri, backupCodes };
}

export async function verifyTotp(code: string): Promise<void> {
  await postOrThrow('/totp/verify', { code, trust_device: false });
}

/** The base32 key of an `otpauth://` URI, for apps that cannot scan; empty when absent. */
export function totpSecret(totpUri: string): string {
  try {
    return new URL(totpUri).searchParams.get('secret') ?? '';
  } catch {
    return '';
  }
}
