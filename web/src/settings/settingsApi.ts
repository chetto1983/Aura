export type SettingKind = 'string' | 'bool' | 'int';

// How a row reaches the running daemon (amendment #188): a hot profile key is `live`
// as soon as it is saved; a boot-bound key is `boot` while its row matches what the
// process started with and `restart` once a save has outrun the running process.
export type SettingApplied = 'live' | 'boot' | 'restart';

export interface SettingItem {
  readonly key: string;
  readonly label: string;
  readonly kind: SettingKind;
  readonly secret: boolean;
  readonly value: string;
  readonly has_value: boolean;
  readonly overridden: boolean;
  readonly applied: SettingApplied;
  readonly updated_at?: string;
  readonly updated_by?: string;
}

export interface SettingsList {
  readonly settings: readonly SettingItem[];
  readonly restart_required: boolean;
  /** The rows behind restart_required, so the banner can name them. */
  readonly restart_keys?: readonly string[];
  /** Whether POST /api/admin/restart can bring this daemon back; absent on an older daemon. */
  readonly restart_supported?: boolean;
}

/** PUT /api/settings/{key}: the written row, plus what the save did to the running daemon. */
export interface SettingWriteResult extends SettingItem {
  /** TELEGRAM_BOT_TOKEN only: whether the save hot-started the bot channel. */
  readonly channel_active?: boolean;
  /** Why the channel did not start, free of the token; set only when channel_active is false. */
  readonly channel_error?: string;
  /** The reconciler's run, on a write that can make minting possible (the management key, the
   * services cap, the route). */
  readonly openrouter_keys?: OpenRouterKeysResult;
}

/** One reconciler run (internal/agui/openrouter_reconcile.go's OpenRouterKeysResult). Labels are
 * OpenRouter's masked form; a key never crosses the wire. */
export interface OpenRouterKeysResult {
  /** Why nothing was minted: management_key_unset. */
  readonly skipped?: string;
  /** The services key's label, when this run minted it. */
  readonly services_label?: string;
  readonly identities_minted: readonly string[];
  /** Identity id → the masked label of the key this run minted for it. */
  readonly minted_labels?: Readonly<Record<string, string>>;
  readonly limits_aligned: readonly string[];
  readonly errors?: readonly string[];
}

/** PUT /api/settings/llm-profile: how many rows it wrote, and the reconciler's run when the
 * profile touched the route. */
export interface LLMProfileWriteResult {
  readonly updated: number;
  readonly restart_required: boolean;
  readonly openrouter_keys?: OpenRouterKeysResult;
}

/** One provider's remembered route (aura.llm_provider_routes): what it was last saved with. */
export interface LLMProviderRoute {
  readonly provider: string;
  readonly base_url: string;
  readonly model: string;
  readonly updated_at?: string;
  readonly updated_by?: string;
}

/** One model the configured endpoint publishes. Rates are per 1M tokens and OpenRouter-only. */
export interface LLMCatalogModel {
  readonly id: string;
  readonly display_name?: string;
  readonly context_window?: number;
  readonly input_per_1m?: number;
  readonly output_per_1m?: number;
  readonly has_price: boolean;
}

export interface TelegramAvailability {
  readonly configured: boolean;
  readonly available: boolean;
  readonly botUsername?: string;
  readonly requiresRestart: boolean;
  readonly error?: string;
}

export interface TelegramLink {
  readonly sessionToken: string;
  readonly deepLink?: string;
  readonly qrSvg?: string;
}

export interface TelegramLinkStatus {
  readonly linked: boolean;
}

/** One Telegram account linked to the signed-in identity. lastSeenAt is null until it writes. */
export interface TelegramAccount {
  readonly telegramUserId: number;
  readonly username: string;
  readonly firstName: string;
  readonly addedAt: string;
  readonly lastSeenAt: string | null;
}

export async function readJSON<T>(res: Response): Promise<T> {
  if (!res.ok) {
    throw new Error(await readErrorMessage(res));
  }
  return (await res.json()) as T;
}

// The API answers a rejected write with {"error": "<why>"}, and for a validation failure
// that string is the only thing that says WHICH value was wrong and how ("must be an int",
// "unknown setting key"). Collapsing it to "HTTP 400" turned an actionable message into a
// shrug, and the panel then had nothing worth showing the operator.
export async function readErrorMessage(res: Response): Promise<string> {
  try {
    const body: unknown = await res.json();
    if (body !== null && typeof body === 'object' && 'error' in body) {
      const message = (body as { readonly error?: unknown }).error;
      if (typeof message === 'string' && message.trim() !== '') return message;
    }
  } catch {
    // Not JSON at all — a proxy error page, or an empty body. The status is all there is.
  }
  return `HTTP ${String(res.status)}`;
}

/** The list's row for the models; a save of the route makes it ask again. */
export const SERVICE_KEY = ['settings', 'service'] as const;

export async function fetchSettings(): Promise<SettingsList> {
  const res = await fetch('/api/settings', {
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
  });
  return readJSON<SettingsList>(res);
}

// A daemon older than migration 0117 has no route memory and answers 404/503. That is not
// an error worth showing: the panel simply falls back to its built-in defaults.
export async function fetchLLMRoutes(): Promise<readonly LLMProviderRoute[]> {
  const res = await fetch('/api/settings/llm-routes', {
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
  });
  if (!res.ok) return [];
  const body = (await res.json()) as { readonly routes?: readonly LLMProviderRoute[] };
  return body.routes ?? [];
}

// The probed route is the one in the FORM, not the saved one: the point is to see what an
// endpoint serves before committing to it.
export async function fetchLLMModels(
  provider: string,
  baseURL: string,
  signal?: AbortSignal,
): Promise<readonly LLMCatalogModel[]> {
  const query = new URLSearchParams({ provider, base_url: baseURL });
  const res = await fetch(`/api/settings/llm-models?${query.toString()}`, {
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
    ...(signal === undefined ? {} : { signal }),
  });
  const body = await readJSON<{ readonly models?: readonly LLMCatalogModel[] }>(res);
  return body.models ?? [];
}

export async function putSetting(key: string, value: string): Promise<SettingWriteResult> {
  const res = await fetch(`/api/settings/${encodeURIComponent(key)}`, {
    method: 'PUT',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    credentials: 'same-origin',
    body: JSON.stringify({ value }),
  });
  return readJSON<SettingWriteResult>(res);
}

export async function putLLMProfile(
  settings: Readonly<Record<string, string>>,
): Promise<LLMProfileWriteResult> {
  const res = await fetch('/api/settings/llm-profile', {
    method: 'PUT',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    credentials: 'same-origin',
    body: JSON.stringify({ settings }),
  });
  return readJSON<LLMProfileWriteResult>(res);
}

export async function deleteSetting(key: string): Promise<{
  readonly key: string;
  readonly deleted: boolean;
  readonly restart_required: boolean;
}> {
  const res = await fetch(`/api/settings/${encodeURIComponent(key)}`, {
    method: 'DELETE',
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
  });
  return readJSON(res);
}

export async function checkTelegramAvailability(token?: string): Promise<TelegramAvailability> {
  const body = token === undefined || token.trim() === '' ? {} : { token };
  const res = await fetch('/api/settings/telegram/check', {
    method: 'POST',
    headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
    credentials: 'same-origin',
    body: JSON.stringify(body),
  });
  return readJSON<TelegramAvailability>(res);
}

export async function createTelegramLink(): Promise<TelegramLink> {
  const res = await fetch('/api/settings/telegram/link', {
    method: 'POST',
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
  });
  return readJSON<TelegramLink>(res);
}

export async function fetchTelegramLinkStatus(sessionToken: string): Promise<TelegramLinkStatus> {
  const res = await fetch(`/api/settings/telegram/${encodeURIComponent(sessionToken)}/status`, {
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
  });
  return readJSON<TelegramLinkStatus>(res);
}

/** The query key of the linked accounts list; whatever links or unlinks an account invalidates it. */
export const TELEGRAM_ACCOUNTS_KEY = ['settings', 'telegram', 'accounts'] as const;

export async function fetchTelegramAccounts(
  signal?: AbortSignal,
): Promise<readonly TelegramAccount[]> {
  const res = await fetch('/api/settings/telegram/accounts', {
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
    ...(signal === undefined ? {} : { signal }),
  });
  return readJSON<readonly TelegramAccount[]>(res);
}

// The unlink answers 204 with no body, so readJSON does not apply. A 404 means this identity has
// no such link (any more): it is reported, and the refetched list shows what is left.
export async function unlinkTelegramAccount(telegramUserId: number): Promise<void> {
  const res = await fetch(`/api/settings/telegram/accounts/${String(telegramUserId)}`, {
    method: 'DELETE',
    headers: { Accept: 'application/json' },
    credentials: 'same-origin',
  });
  if (!res.ok) throw new Error(await readErrorMessage(res));
}
