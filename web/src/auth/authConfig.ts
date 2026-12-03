// The `/api/auth/config` read, the CSRF cookie, and the POST to an Authula route. The logout
// (useLogoutSession), LoginPage (sign-in flow) and the Settings security section all use it, so
// the provider detection and the CSRF defaults are defined exactly once.

import { isTrue } from '../api/json';

export async function readJSON(res: Response): Promise<unknown> {
  const text = await res.text();
  if (text.trim() === '') return {};
  return JSON.parse(text) as unknown;
}

function stringField(source: unknown, key: string): string {
  if (source === null || typeof source !== 'object') return '';
  const value = (source as Record<string, unknown>)[key];
  return typeof value === 'string' ? value : '';
}

export function booleanField(source: unknown, key: string): boolean {
  if (source === null || typeof source !== 'object') return false;
  const value = (source as Record<string, unknown>)[key];
  return isTrue(value) || value === 'true';
}

function valueOrFallback(value: string, fallback: string): string {
  return value === '' ? fallback : value;
}

function readCookie(name: string): string {
  const prefix = `${name}=`;
  return (
    document.cookie
      .split(';')
      .map((part) => part.trim())
      .find((part) => part.startsWith(prefix))
      ?.slice(prefix.length) ?? ''
  );
}

export interface AuthulaConfig {
  readonly basePath: string;
  readonly csrfCookieName: string;
  readonly csrfHeaderName: string;
  /** Empty when neither the config nor its response header carries one: the cookie is read at POST time. */
  readonly csrfToken: string;
}

/** Authula's own defaults, for a page that must still try a sign-in when the config read fails. */
export const defaultAuthulaConfig: AuthulaConfig = {
  basePath: '/auth',
  csrfCookieName: '__Host-authula_csrf_token',
  csrfHeaderName: 'X-AUTHULA-CSRF-TOKEN',
  csrfToken: '',
};

export interface AuthConfig {
  /** Null when the provider is not Authula or the read fails. */
  readonly authula: AuthulaConfig | null;
  /** The first-run bootstrap form is open: no operator exists yet. */
  readonly bootstrapAvailable: boolean;
}

const unknownAuthConfig: AuthConfig = { authula: null, bootstrapAvailable: false };

/** Reads `/api/auth/config`. */
export async function readAuthConfig(): Promise<AuthConfig> {
  try {
    const res = await fetch('/api/auth/config', {
      headers: { Accept: 'application/json' },
      credentials: 'same-origin',
    });
    if (!res.ok) return unknownAuthConfig;
    const raw = await readJSON(res);
    if (stringField(raw, 'provider') !== 'authula') return unknownAuthConfig;

    const csrfHeaderName = valueOrFallback(
      stringField(raw, 'csrf_header_name'),
      defaultAuthulaConfig.csrfHeaderName,
    );
    return {
      authula: {
        basePath: valueOrFallback(
          stringField(raw, 'auth_base_path'),
          defaultAuthulaConfig.basePath,
        ),
        csrfCookieName: valueOrFallback(
          stringField(raw, 'csrf_cookie_name'),
          defaultAuthulaConfig.csrfCookieName,
        ),
        csrfHeaderName,
        csrfToken: valueOrFallback(
          stringField(raw, 'csrf_token'),
          res.headers.get(csrfHeaderName) ?? '',
        ),
      },
      bootstrapAvailable: booleanField(raw, 'bootstrap_available'),
    };
  } catch {
    return unknownAuthConfig;
  }
}

export async function fetchAuthulaConfig(): Promise<AuthulaConfig | null> {
  return (await readAuthConfig()).authula;
}

/** The headers of a state-changing `/auth/*` request; null without a CSRF token. */
export function authulaPostHeaders(config: AuthulaConfig): Record<string, string> | null {
  const token = config.csrfToken || readCookie(config.csrfCookieName);
  if (token === '') return null;
  return { 'Content-Type': 'application/json', [config.csrfHeaderName]: token };
}

/** A refused `/auth/*` request; status 0 when it never reached Authula. */
export class AuthRequestError extends Error {
  constructor(readonly status: number) {
    super(`auth request failed (${String(status)})`);
    this.name = 'AuthRequestError';
  }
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
