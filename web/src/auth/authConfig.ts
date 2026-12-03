// Shared parsing helpers for the `/api/auth/config` response + CSRF cookie.
// Used by the logout (useLogoutSession), LoginPage (sign-in flow) and the Settings security
// section; kept in one module so the authula provider-detection logic is defined exactly once.

import { isTrue } from '../api/json';

export async function readJSON(res: Response): Promise<unknown> {
  const text = await res.text();
  if (text.trim() === '') return {};
  return JSON.parse(text) as unknown;
}

export function stringField(source: unknown, key: string): string {
  if (source === null || typeof source !== 'object') return '';
  const value = (source as Record<string, unknown>)[key];
  return typeof value === 'string' ? value : '';
}

export function booleanField(source: unknown, key: string): boolean {
  if (source === null || typeof source !== 'object') return false;
  const value = (source as Record<string, unknown>)[key];
  return isTrue(value) || value === 'true';
}

export function valueOrFallback(value: string, fallback: string): string {
  return value === '' ? fallback : value;
}

export function readCookie(name: string): string {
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
  readonly csrfHeaderName: string;
  /** Empty when neither the config, its response header nor the cookie carries one. */
  readonly csrfToken: string;
}

const defaultAuthulaBasePath = '/auth';
const defaultCSRFCookieName = '__Host-authula_csrf_token';
const defaultCSRFHeaderName = 'X-AUTHULA-CSRF-TOKEN';

/** Reads `/api/auth/config`; null when the provider is not Authula or the read fails. */
export async function fetchAuthulaConfig(): Promise<AuthulaConfig | null> {
  try {
    const res = await fetch('/api/auth/config', {
      headers: { Accept: 'application/json' },
      credentials: 'same-origin',
    });
    if (!res.ok) return null;
    const raw = await readJSON(res);
    if (stringField(raw, 'provider') !== 'authula') return null;

    const csrfCookieName = valueOrFallback(
      stringField(raw, 'csrf_cookie_name'),
      defaultCSRFCookieName,
    );
    const csrfHeaderName = valueOrFallback(
      stringField(raw, 'csrf_header_name'),
      defaultCSRFHeaderName,
    );
    return {
      basePath: valueOrFallback(stringField(raw, 'auth_base_path'), defaultAuthulaBasePath),
      csrfHeaderName,
      csrfToken: valueOrFallback(
        stringField(raw, 'csrf_token'),
        res.headers.get(csrfHeaderName) ?? readCookie(csrfCookieName),
      ),
    };
  } catch {
    return null;
  }
}

/** The headers of a state-changing `/auth/*` request; null without a CSRF token. */
export function authulaPostHeaders(config: AuthulaConfig): Record<string, string> | null {
  if (config.csrfToken === '') return null;
  return { 'Content-Type': 'application/json', [config.csrfHeaderName]: config.csrfToken };
}
