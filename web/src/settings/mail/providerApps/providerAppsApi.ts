// providerAppsApi.ts reads and saves the admin-set OAuth client of each managed mail provider
// (internal/agui/mail_provider_apps_api.go). A member's rows carry only `configured`; the client
// ID, tenant and the relay redirect URI are the admin's, and the secret never comes back.

import { getJSON, isTrue } from '../../../api/json';
import { putJSON, stringValue } from '../../../governance/governanceApi';
import { PROVIDER_APPS, type ManagedProviderId } from './providerApps';

const PROVIDER_APPS_PATH = '/api/mail/provider-apps';
export const PROVIDER_APPS_KEY = ['mail', 'provider-apps'] as const;

export interface ProviderApp {
  readonly provider: ManagedProviderId;
  readonly configured: boolean;
  readonly clientId: string;
  readonly tenantId: string;
  readonly secretSet: boolean;
  readonly redirectUri: string;
}

export interface ProviderAppInput {
  readonly clientId: string;
  readonly tenantId?: string;
  readonly clientSecret?: string;
}

function providerApp(value: unknown): ProviderApp | null {
  if (value === null || typeof value !== 'object') return null;
  const raw = value as Record<string, unknown>;
  const provider = PROVIDER_APPS.find((def) => def.id === raw.provider)?.id;
  if (provider === undefined) return null;
  return {
    provider,
    configured: isTrue(raw.configured),
    clientId: stringValue(raw.clientId),
    tenantId: stringValue(raw.tenantId),
    secretSet: isTrue(raw.secretSet),
    redirectUri: stringValue(raw.redirectUri),
  };
}

/** GET /api/mail/provider-apps — which managed providers have an admin-set OAuth client. */
export async function listProviderApps(): Promise<readonly ProviderApp[]> {
  const raw = await getJSON<{ providers?: readonly unknown[] }>(PROVIDER_APPS_PATH);
  return (raw.providers ?? []).flatMap((entry): ProviderApp[] => {
    const app = providerApp(entry);
    return app === null ? [] : [app];
  });
}

/** PUT /api/mail/provider-apps/{provider} — admin only. An empty clientSecret keeps the stored
 * one while the client ID is unchanged; otherwise the server answers 400 with the reason. */
export async function saveProviderApp(
  provider: ManagedProviderId,
  input: ProviderAppInput,
): Promise<ProviderApp> {
  const raw = await putJSON<unknown>(
    `${PROVIDER_APPS_PATH}/${encodeURIComponent(provider)}`,
    input,
  );
  const app = providerApp(raw);
  if (app === null) throw new Error('malformed provider app response');
  return app;
}
