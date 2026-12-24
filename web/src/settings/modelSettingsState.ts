import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useQueryClient, type QueryClient } from '@tanstack/react-query';
import { REASONING_CAPABILITIES_QUERY_KEY } from '../chat/composer/useReasoningCapabilities';
import {
  deleteSetting,
  fetchLLMRoutes,
  fetchSettings,
  putLLMProfile,
  putSetting,
  SERVICE_KEY,
  type LLMProviderRoute,
  type OpenRouterKeysResult,
  type SettingItem,
} from './settingsApi';
import { ALL_SETTINGS, type SettingDef, type SettingsKey } from './modelSettingsDefs';
import { EMBEDDING_ROUTE_KEYS } from './embeddingBackendState';
import type { EmbeddingRoute } from './embeddingSpaceApi';

/** A row, and whether what it says of the stored value could not be read again. */
export type LoadedRow = SettingItem & { readonly unread?: boolean };

export interface LoadedState {
  readonly rows: Record<string, LoadedRow>;
  readonly values: Record<string, string>;
  readonly initial: Record<string, string>;
  readonly restartRequired: boolean;
  /** The keys behind restartRequired (amendment #188); empty on an older daemon. */
  readonly restartKeys: readonly string[];
  /** Whether the banner may offer the in-app restart; false on a daemon that cannot come back. */
  readonly restartSupported: boolean;
}

export type LoadStatus = 'loading' | 'ready' | 'error';

// Mirrors the daemon's hotLLMProfileKeys (internal/agui/settings_api.go): these rows go
// through PUT /api/settings/llm-profile in one prepare→persist→publish batch.
const HOT_LLM_PROFILE_KEYS = new Set<SettingsKey>([
  'AURA_LLM_PROVIDER',
  'AURA_LLM_BASE_URL',
  'AURA_LLM_MODEL',
  'AURA_LLM_MAX_TOKENS',
  'AURA_MODEL_CONTEXT_WINDOW',
  'AURA_MODEL_MAX_OUTPUT_TOKENS',
  'AURA_CONTEXT_COMPACTION_TRIGGER_PERCENT',
  'AURA_OPENROUTER_PROVIDER_SORT',
  'AURA_LOOP_MAX_STEPS',
  'AURA_LOOP_MAX_WALLCLOCK_SEC',
]);

// Mirrors the daemon's callTimeSettingKeys (internal/agui/settings_api_authz.go): read on every
// use, so live whether or not a row is saved.
const CALL_TIME_SETTING_KEYS = new Set<SettingsKey>([
  'AURA_OPENROUTER_MANAGEMENT_KEY',
  'AURA_OPENROUTER_SERVICES_CAP_USD',
  'AURA_IMAGE_MODEL',
  'AURA_VIDEO_MODEL',
  'AURA_DECIDE_MODEL',
  'ANTHROPIC_API_KEY',
]);

// Mirrors the daemon's modelRouteKeys (internal/agui/settings_api.go): the route itself, which
// a held save keeps on the form. The rest of the profile batch is merged over the stored route.
const MODEL_ROUTE_KEYS = new Set<SettingsKey>([
  'AURA_LLM_PROVIDER',
  'AURA_LLM_BASE_URL',
  'AURA_LLM_MODEL',
]);

export function isModelRouteKey(key: SettingsKey): boolean {
  return MODEL_ROUTE_KEYS.has(key);
}

// Rows the route profile needs already stored: the daemon checks a Claude route against the
// account's models, which it can only list with the house key, so the key is written first.
const PRE_PROFILE_KEYS = new Set<SettingsKey>(['ANTHROPIC_API_KEY']);

function emptyItem(def: SettingDef): SettingItem {
  const live = HOT_LLM_PROFILE_KEYS.has(def.key) || CALL_TIME_SETTING_KEYS.has(def.key);
  return {
    key: def.key,
    label: def.key,
    kind: def.kind,
    secret: def.secret === true,
    value: '',
    has_value: false,
    overridden: false,
    applied: live ? 'live' : 'boot',
  };
}

export function settingRow(loaded: LoadedState, def: SettingDef): LoadedRow {
  return loaded.rows[def.key] ?? emptyItem(def);
}

// The state always holds every key, not just the rendered subset: a page scoped to some keys
// still needs the whole row set so `resolveProvider` can read the base URL another page
// owns, and so a reload after a reset repopulates untouched panes consistently.
function buildState(list: Awaited<ReturnType<typeof fetchSettings>>): LoadedState {
  const byKey = Object.fromEntries(list.settings.map((item) => [item.key, item]));
  const rows: Record<string, SettingItem> = {};
  const values: Record<string, string> = {};
  const initial: Record<string, string> = {};
  for (const def of ALL_SETTINGS) {
    const item = byKey[def.key] ?? emptyItem(def);
    rows[def.key] = item;
    const value = item.secret ? '' : item.value;
    values[def.key] = value;
    initial[def.key] = value;
  }
  return {
    rows,
    values,
    initial,
    restartRequired: list.restart_required,
    restartKeys: list.restart_keys ?? [],
    restartSupported: list.restart_supported ?? false,
  };
}

// withEdits lays the held edits over the reloaded rows. `initial` stays the stored value, so
// they remain dirty and the next save sends them.
function withEdits(
  state: LoadedState,
  values: Readonly<Record<string, string>>,
  keys: readonly SettingsKey[],
): LoadedState {
  if (keys.length === 0) return state;
  const edits = Object.fromEntries(keys.map((key) => [key, values[key] ?? '']));
  return { ...state, values: { ...state.values, ...edits } };
}

// errorMessage pulls the human part out of whatever the API layer threw. settingsApi
// already unwraps the server's {"error": "..."} body, so for a rejected write this is the
// validation reason itself ("must be an int") rather than a status code.
function errorMessage(err: unknown): string {
  if (err instanceof Error && err.message.trim() !== '') return err.message;
  return String(err);
}

/** What a save did beyond writing rows: every reconciler run its writes triggered, in write
 * order. The first-run route step reads it to show the keys minted and what OpenRouter refused. */
export interface SaveOutcome {
  readonly openRouterKeys: readonly OpenRouterKeysResult[];
}

/** Why a row could not be put back to its default, or, `restored`, why the page could not show it
 * once it was. */
export interface ResetFailure {
  readonly message: string;
  readonly restored: boolean;
}

/** What the last save wrote, until the next edit: the rows it sent, and whether it kept the route
 * on the form for a later save. */
export interface SaveReport {
  readonly written: readonly SettingsKey[];
  readonly routeHeld: boolean;
}

/** What to say of a save that kept the route on the form, where "saved" alone would read as the
 * route switched. A first Claude setup saves the key alone, and picking a model is its next step. */
export function heldSaveKey(saved: SaveReport): string | undefined {
  if (!saved.routeHeld) return undefined;
  return saved.written.includes('ANTHROPIC_API_KEY')
    ? 'settings.claude.keySaved'
    : 'settings.provider.routeHeld';
}

// The keys whose value differs between the two.
function changedKeys(
  values: Readonly<Record<string, string>>,
  base: Readonly<Record<string, string>>,
): readonly SettingsKey[] {
  return ALL_SETTINGS.map((def) => def.key).filter((key) => values[key] !== base[key]);
}

// What the server holds after writes that no re-read has confirmed: a save that failed halfway
// must not leave the form comparing against values that are gone.
function markStored(
  state: LoadedState,
  sent: Readonly<Record<string, string>>,
  keys: readonly SettingsKey[],
): LoadedState {
  if (keys.length === 0) return state;
  const rows = { ...state.rows };
  const initial = { ...state.initial };
  for (const key of keys) {
    const row = rows[key];
    if (row === undefined) continue;
    const value = sent[key] ?? '';
    rows[key] = { ...row, overridden: true, has_value: value !== '', unread: false };
    // A stored secret never comes back, so the form has nothing to compare it with.
    if (!row.secret) initial[key] = value;
  }
  return { ...state, rows, initial };
}

export interface ModelSettingsState {
  readonly loaded: LoadedState | undefined;
  readonly loadStatus: LoadStatus;
  /** What each provider was last saved with (aura.llm_provider_routes); empty on an older daemon. */
  readonly routes: readonly LLMProviderRoute[];
  readonly saving: boolean;
  readonly resetting: string | undefined;
  readonly saved: SaveReport | undefined;
  readonly saveError: string | undefined;
  readonly resetError: ResetFailure | undefined;
  readonly dirtyKeys: readonly SettingsKey[];
  readonly reload: () => Promise<void>;
  readonly setValue: (key: SettingsKey, value: string) => void;
  /** `holdRoute` saves every row but the route (provider, base URL, model), and keeps the route's
   *  edits on the form: the route cannot be saved yet, so the save is not complete and
   *  `onComplete` waits. */
  readonly save: (
    onComplete?: (outcome: SaveOutcome) => void | Promise<void>,
    holdRoute?: boolean,
  ) => Promise<void>;
  /** Completes without saving, as Skip does, still reporting what earlier held saves ran. */
  readonly finish: (onComplete: (outcome: SaveOutcome) => void | Promise<void>) => Promise<void>;
  readonly resetSetting: (key: SettingsKey) => Promise<void>;
  /** This embedding route was applied, by its own button: it is stored now. */
  readonly routeApplied: (route: EmbeddingRoute) => Promise<void>;
  /** Asks again only whether something waits for a restart: the form stays as it is. */
  readonly rereadRestart: () => Promise<void>;
}

type RestartFlags = Pick<LoadedState, 'restartRequired' | 'restartKeys' | 'restartSupported'>;

/** The rows of `keys` as read, and whether anything waits for a restart. The form's values stay,
 * and so does what counts as stored: a route applied by deleting its rows is read back as the last
 * boot's until Aura restarts. */
function withStored(
  state: LoadedState,
  stored: LoadedState,
  keys: readonly SettingsKey[],
): LoadedState {
  const rows = { ...state.rows };
  for (const key of keys) {
    const row = stored.rows[key];
    if (row !== undefined) rows[key] = row;
  }
  const { restartRequired, restartKeys, restartSupported }: RestartFlags = stored;
  return { ...state, rows, restartRequired, restartKeys, restartSupported };
}

/** What the cockpit shows of the model route, elsewhere than in this form. */
async function rereadRoute(queryClient: QueryClient) {
  await Promise.all(
    [['me'], REASONING_CAPABILITIES_QUERY_KEY, SERVICE_KEY].map((queryKey) =>
      queryClient.invalidateQueries({ queryKey }),
    ),
  );
}

// useModelSettings owns the load/dirty/save/reset machinery for one settings form. `scope` is
// the set of keys THIS form may write: one that shows only the token budgets must not push
// the backend rows it happens to be holding in state.
export function useModelSettings(scope: readonly SettingDef[]): ModelSettingsState {
  const queryClient = useQueryClient();
  const [loaded, setLoaded] = useState<LoadedState | undefined>(undefined);
  const [routes, setRoutes] = useState<readonly LLMProviderRoute[]>([]);
  const [loadStatus, setLoadStatus] = useState<LoadStatus>('loading');
  const [saving, setSaving] = useState(false);
  const [resetting, setResetting] = useState<string | undefined>(undefined);
  const [saved, setSaved] = useState<SaveReport | undefined>(undefined);
  // Separate from loadStatus on purpose — a save that fails is not a load that failed.
  const [saveError, setSaveError] = useState<string | undefined>(undefined);
  const [resetError, setResetError] = useState<ResetFailure | undefined>(undefined);
  // A held save still runs the reconciler (the management key, the services cap): its runs are
  // reported by the save that completes, or by Skip, so the first-run step sees the keys it minted.
  const heldRuns = useRef<OpenRouterKeysResult[]>([]);
  const completeWith = useCallback(
    async (
      onComplete: ((outcome: SaveOutcome) => void | Promise<void>) | undefined,
      runs: readonly OpenRouterKeysResult[],
    ) => {
      const openRouterKeys = [...heldRuns.current, ...runs];
      heldRuns.current = [];
      await onComplete?.({ openRouterKeys });
    },
    [],
  );

  // The route memory is loaded beside the settings but never gates them: a daemon without
  // it (or a failing read) leaves the panel on its built-in fallbacks rather than on the
  // "couldn't load settings" alert.
  const reloadRoutes = useCallback(async () => {
    try {
      setRoutes(await fetchLLMRoutes());
    } catch {
      setRoutes([]);
    }
  }, []);

  const reload = useCallback(async () => {
    setLoadStatus('loading');
    try {
      const settings = await fetchSettings();
      setLoaded(buildState(settings));
      setLoadStatus('ready');
    } catch {
      setLoadStatus('error');
    }
    await reloadRoutes();
  }, [reloadRoutes]);

  useEffect(() => {
    let cancelled = false;
    void fetchSettings()
      .then((settings) => {
        if (cancelled) return;
        setLoaded(buildState(settings));
        setLoadStatus('ready');
      })
      .catch(() => {
        if (cancelled) return;
        setLoadStatus('error');
      });
    void fetchLLMRoutes()
      .then((list) => {
        if (!cancelled) setRoutes(list);
      })
      .catch(() => {
        if (!cancelled) setRoutes([]);
      });
    return () => {
      cancelled = true;
    };
  }, []);

  const dirtyKeys = useMemo(() => {
    if (loaded === undefined) return [];
    return scope
      .filter((def) => {
        // The route keys are not this save's: the daemon refuses them on PUT, and the
        // embedding card applies them together after its preview.
        if (EMBEDDING_ROUTE_KEYS.has(def.key)) return false;
        const value = loaded.values[def.key] ?? '';
        // A secret never round-trips its stored value, so "unchanged" is indistinguishable
        // from "empty": only a non-empty box counts as an edit.
        if (def.secret) return value.trim() !== '';
        return value !== (loaded.initial[def.key] ?? '');
      })
      .map((def) => def.key);
  }, [loaded, scope]);

  const setValue = useCallback((key: SettingsKey, value: string) => {
    setLoaded((prev) =>
      prev === undefined ? prev : { ...prev, values: { ...prev.values, [key]: value } },
    );
    setSaved(undefined);
    setSaveError(undefined);
    setResetError(undefined);
  }, []);

  const reread = useCallback(async (keys: readonly SettingsKey[]) => {
    try {
      const stored = buildState(await fetchSettings());
      setLoaded((prev) => (prev === undefined ? prev : withStored(prev, stored, keys)));
    } catch {
      // Who asks has said what failed already, and the next read of the page brings it.
    }
  }, []);
  const rereadRestart = useCallback(() => reread([]), [reread]);

  const save = useCallback(
    async (onComplete?: (outcome: SaveOutcome) => void | Promise<void>, holdRoute = false) => {
      if (loaded === undefined || saving) return;
      if (dirtyKeys.length === 0) {
        await completeWith(onComplete, []);
        return;
      }
      setSaving(true);
      setSaved(undefined);
      setSaveError(undefined);
      setResetError(undefined);
      const openRouterKeys: OpenRouterKeysResult[] = [];
      const stored: SettingsKey[] = [];
      const putRow = async (key: SettingsKey) => {
        const written = await putSetting(key, loaded.values[key] ?? '');
        stored.push(key);
        if (written.openrouter_keys !== undefined) openRouterKeys.push(written.openrouter_keys);
      };
      const held = holdRoute ? dirtyKeys.filter(isModelRouteKey) : [];
      const profileKeys = dirtyKeys.filter(
        (key) => HOT_LLM_PROFILE_KEYS.has(key) && !held.includes(key),
      );
      const putProfile = async () => {
        if (profileKeys.length === 0) return;
        const written = await putLLMProfile(
          Object.fromEntries(profileKeys.map((key) => [key, loaded.values[key] ?? ''])),
        );
        stored.push(...profileKeys);
        if (written.openrouter_keys !== undefined) openRouterKeys.push(written.openrouter_keys);
        await rereadRoute(queryClient);
      };
      try {
        for (const key of dirtyKeys.filter((key) => PRE_PROFILE_KEYS.has(key))) await putRow(key);
        if (!holdRoute) await putProfile();
        for (const key of dirtyKeys.filter(
          (key) => !HOT_LLM_PROFILE_KEYS.has(key) && !PRE_PROFILE_KEYS.has(key),
        )) {
          await putRow(key);
        }
        // A held profile carries no route, but the daemon prepares the merged one: a stored route
        // its account cannot serve yet refuses the batch, and that must not cost the rows beside it.
        if (holdRoute) await putProfile();
        const settings = await fetchSettings();
        // What this save did not send stays on the form: a held route, an embedding route not
        // yet applied, and what was typed while the save was on its way.
        setLoaded((prev) => {
          const form = prev ?? loaded;
          const unapplied = changedKeys(loaded.values, loaded.initial).filter((key) =>
            EMBEDDING_ROUTE_KEYS.has(key),
          );
          const since = changedKeys(form.values, loaded.values);
          return withEdits(buildState(settings), form.values, [...held, ...unapplied, ...since]);
        });
        // The save just wrote this provider's route memory server-side; re-read it so a
        // switch away and back in the same session restores what was actually saved.
        await reloadRoutes();
        setSaved({
          written: dirtyKeys.filter((key) => !held.includes(key)),
          routeHeld: held.length > 0,
        });
        if (held.length === 0) await completeWith(onComplete, openRouterKeys);
        else heldRuns.current.push(...openRouterKeys);
      } catch (err) {
        // Deliberately NOT setLoadStatus('error'): that swaps the whole panel for the
        // "couldn't LOAD settings" alert, which throws away everything the operator just
        // typed and blames the wrong operation. A failed save leaves the form standing, with
        // the edits intact and the server's reason next to the button that failed.
        setSaveError(errorMessage(err));
        setLoaded((prev) => markStored(prev ?? loaded, loaded.values, stored));
        if (stored.length > 0) await rereadRestart();
      } finally {
        setSaving(false);
      }
    },
    [completeWith, dirtyKeys, loaded, queryClient, reloadRoutes, rereadRestart, saving],
  );

  const finish = useCallback(
    (onComplete: (outcome: SaveOutcome) => void | Promise<void>) => completeWith(onComplete, []),
    [completeWith],
  );

  const resetSetting = useCallback(
    async (key: SettingsKey) => {
      if (loaded === undefined || resetting !== undefined) return;
      setResetting(key);
      setResetError(undefined);
      // A refused save's message stands while there is something it speaks of.
      if (changedKeys(loaded.values, loaded.initial).every((edited) => edited === key)) {
        setSaveError(undefined);
      }
      let restored = false;
      try {
        await deleteSetting(key);
        restored = true;
        if (HOT_LLM_PROFILE_KEYS.has(key)) {
          await rereadRoute(queryClient);
        }
        // Not `reload`: the form stays up, and keeps what is typed in the other rows, and in
        // this one if it was typed after the reset was asked.
        const settings = await fetchSettings();
        setLoaded((prev) => {
          const next = buildState(settings);
          if (prev === undefined) return next;
          const kept = changedKeys(prev.values, prev.initial).filter(
            (edited) => edited !== key || prev.values[key] !== loaded.values[key],
          );
          return withEdits(next, prev.values, kept);
        });
        await reloadRoutes();
      } catch (err) {
        setResetError({ message: errorMessage(err), restored });
        if (!restored) return;
        setLoaded((prev) => {
          const row = prev?.rows[key];
          if (prev === undefined || row === undefined) return prev;
          // Whether a value is left, from the environment say, is what was not read.
          const unread = { ...row, overridden: false, unread: true };
          return { ...prev, rows: { ...prev.rows, [key]: unread } };
        });
      } finally {
        setResetting(undefined);
      }
    },
    [loaded, queryClient, reloadRoutes, resetting],
  );

  const routeApplied = useCallback(
    async (route: EmbeddingRoute) => {
      // What was sent, not what the form holds by now: what was typed meanwhile is still an edit.
      // It is marked at once, as the daemon may be too busy restarting to be read.
      setLoaded((prev) =>
        prev === undefined ? prev : { ...prev, initial: { ...prev.initial, ...route } },
      );
      const sent = ALL_SETTINGS.map((def) => def.key).filter((key) =>
        EMBEDDING_ROUTE_KEYS.has(key),
      );
      await reread(sent);
    },
    [reread],
  );

  return {
    loaded,
    loadStatus,
    routes,
    saving,
    resetting,
    saved,
    saveError,
    resetError,
    dirtyKeys,
    reload,
    setValue,
    save,
    finish,
    resetSetting,
    routeApplied,
    rereadRestart,
  };
}
