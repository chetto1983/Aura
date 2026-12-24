import type { LLMProviderRoute, SettingKind } from './settingsApi';

export const OPENROUTER_BASE_URL = 'https://openrouter.ai/api/v1';
export const OPENROUTER_MODEL = 'deepseek/deepseek-v4-flash:nitro';
// The local chat server, the `localllm` compose profile, not the vLLM sidecar this
// used to name:
// `aura-vllm-chat` resolves nowhere in any compose file, so the Local button wrote a
// base URL pointing at a host that does not exist.
export const LOCAL_BASE_URL = 'http://aura-llm:8084/v1';
export const LOCAL_MODEL = 'gemma-4-12b';
export const OLLAMA_BASE_URL = 'http://host.docker.internal:11434/v1';
export const OLLAMA_MODEL = 'gemma4:31b-cloud';
export const CLOUD_PROVIDER = 'openrouter';
export const LOCAL_PROVIDER = 'llamacpp';
export const OLLAMA_PROVIDER = 'ollama';
export const CHATGPT_PROVIDER = 'chatgpt';
export const CHATGPT_BASE_URL = 'https://api.openai.com/v1';
export const CLAUDE_PROVIDER = 'anthropic';
export const CLAUDE_BASE_URL = 'https://api.anthropic.com';

export type SettingsKey =
  | 'AURA_LLM_MODEL'
  | 'AURA_LLM_BASE_URL'
  | 'AURA_LLM_PROVIDER'
  | 'AURA_OPENROUTER_PROVIDER_SORT'
  | 'AURA_OPENROUTER_SERVICES_CAP_USD'
  | 'AURA_OPENROUTER_MANAGEMENT_KEY'
  | 'ANTHROPIC_API_KEY'
  | 'AURA_LLM_MAX_TOKENS'
  | 'AURA_MODEL_CONTEXT_WINDOW'
  | 'AURA_CONTEXT_COMPACTION_TRIGGER_PERCENT'
  | 'AURA_MODEL_MAX_OUTPUT_TOKENS'
  | 'AURA_LOOP_MAX_STEPS'
  | 'AURA_LOOP_MAX_WALLCLOCK_SEC'
  | 'AURA_LOOP_BACKGROUND_AFTER_SEC'
  | 'AURA_LOOP_BACKGROUND_MAX_SEC'
  | 'AURA_EMBED_MODEL'
  | 'AURA_EMBED_BASE_URL'
  | 'AURA_EMBED_CLOUD_BASE_URL'
  | 'AURA_EMBED_CLOUD_API_KEY'
  | 'AURA_TTS_MODEL'
  | 'AURA_TTS_CLOUD_VOICE'
  | 'AURA_STT_CLOUD_MODEL'
  | 'AURA_IMAGE_MODEL'
  | 'AURA_VIDEO_MODEL'
  | 'AURA_DECIDE_MODEL';

export interface SettingDef {
  readonly key: SettingsKey;
  readonly kind: SettingKind;
  readonly secret?: boolean;
  readonly labelKey: string;
  readonly placeholder?: string;
  /** One line under the input saying what the number governs, for knobs whose label
   *  alone reads ambiguously (two output caps side by side, a step vs. a token). */
  readonly helpKey?: string;
  /** The words of the settings' pages, where they differ from the first run's. */
  readonly plainLabelKey?: string;
  /** null where the page's row says nothing under its control. */
  readonly plainHelpKey?: string | null;
  /** A second sentence of a key's row, said only while there is no key. */
  readonly unsetHelpKey?: string;
  /** A closed set of values, drawn as a select instead of a text box. */
  readonly options?: readonly SettingOption[];
}

export interface SettingOption {
  readonly value: string;
  readonly labelKey: string;
}

// The monthly cap of the key Aura mints for speech, embeddings and vision. It comes BEFORE the
// management key on purpose: a save writes the rows outside the hot profile in this order, so
// the management key's PUT runs the reconciler with the cap already stored and one pass mints
// both keys.
const SERVICES_CAP_SETTING: SettingDef = {
  key: 'AURA_OPENROUTER_SERVICES_CAP_USD',
  kind: 'string',
  labelKey: 'settings.fields.openRouterServicesCap',
  placeholder: '10',
  helpKey: 'settings.help.openRouterServicesCap',
  plainLabelKey: 'settings.spending.cap',
  plainHelpKey: 'settings.spending.capHelp',
};

// The one OpenRouter credential an admin types: Aura mints every other key from it and reads
// the account's spend with it, and it cannot call a model. It is outside the hot profile
// batch, so it is saved as its own row.
const MANAGEMENT_KEY_SETTING: SettingDef = {
  key: 'AURA_OPENROUTER_MANAGEMENT_KEY',
  kind: 'string',
  secret: true,
  labelKey: 'settings.fields.openRouterManagementKey',
  placeholder: 'sk-or-v1-...',
  helpKey: 'settings.help.openRouterManagementKey',
  plainLabelKey: 'settings.spending.managementKey',
  plainHelpKey: 'settings.spending.managementKeyHelp',
};

export const PRIMARY_SETTINGS: readonly SettingDef[] = [
  // The Claude route's house key, shown on that route only. It comes before the model because
  // the daemon lists the account's models with the stored key, so a first setup saves it first.
  {
    key: 'ANTHROPIC_API_KEY',
    kind: 'string',
    secret: true,
    labelKey: 'settings.claude.apiKey',
    plainLabelKey: 'settings.modelsPage.key',
    placeholder: 'sk-ant-...',
    helpKey: 'settings.claude.apiKeyHelp',
    plainHelpKey: 'settings.modelsPage.keyHelp',
    unsetHelpKey: 'settings.modelsPage.keyUnset',
  },
  {
    key: 'AURA_LLM_MODEL',
    kind: 'string',
    labelKey: 'settings.fields.primaryModel',
    plainLabelKey: 'settings.modelsPage.model',
    placeholder: 'deepseek/deepseek-v4-flash:nitro',
  },
  {
    key: 'AURA_LLM_BASE_URL',
    kind: 'string',
    labelKey: 'settings.fields.primaryBaseUrl',
    plainLabelKey: 'settings.modelsPage.address',
    placeholder: OPENROUTER_BASE_URL,
  },
  // OpenRouter's provider.sort. Hot: a save reaches the next call. Measured on the lab VM
  // 2026-11-28: the price-weighted default kept a long thread on a provider that took 23-46 s.
  {
    key: 'AURA_OPENROUTER_PROVIDER_SORT',
    kind: 'string',
    labelKey: 'settings.fields.openRouterProviderSort',
    helpKey: 'settings.help.openRouterProviderSort',
    plainHelpKey: 'settings.modelsPage.orderHelp',
    options: [
      { value: '', labelKey: 'settings.openRouterSort.default' },
      { value: 'price', labelKey: 'settings.openRouterSort.price' },
      { value: 'throughput', labelKey: 'settings.openRouterSort.throughput' },
      { value: 'latency', labelKey: 'settings.openRouterSort.latency' },
    ],
  },
  // Both show on every route: OpenRouter serves generation, and can serve embeddings, whatever
  // the chat runs on.
  SERVICES_CAP_SETTING,
  MANAGEMENT_KEY_SETTING,
  // Generation is served by OpenRouter whatever the chat route is, so the two media models show
  // on every route. Each is read on every generation call: a saved model is live for the next
  // image or video.
  {
    key: 'AURA_IMAGE_MODEL',
    kind: 'string',
    labelKey: 'settings.fields.imageModel',
    plainLabelKey: 'settings.modelsPage.images',
    placeholder: 'microsoft/mai-image-2.6',
    helpKey: 'settings.help.mediaModel',
    plainHelpKey: 'settings.modelsPage.mediaHelp',
  },
  {
    key: 'AURA_VIDEO_MODEL',
    kind: 'string',
    labelKey: 'settings.fields.videoModel',
    plainLabelKey: 'settings.modelsPage.video',
    placeholder: 'minimax/hailuo-3-max',
    helpKey: 'settings.help.mediaModel',
    // The image row above says it for both.
    plainHelpKey: null,
  },
];

// AURA_LLM_PROVIDER is loaded and saved like any other row but never rendered: the
// Route buttons are its editor. It has to be here: provider, base URL and model
// form the hot runtime route, so moving the URL without its provider would publish the
// previous adapter against the new endpoint (live 2026-07-27: llama.cpp pointed at
// OpenRouter).
export const ROUTING_SETTINGS: readonly SettingDef[] = [
  {
    key: 'AURA_LLM_PROVIDER',
    kind: 'string',
    labelKey: 'settings.fields.primaryProvider',
    plainLabelKey: 'settings.modelsPage.service',
  },
];

export const TOKEN_SETTINGS: readonly SettingDef[] = [
  {
    key: 'AURA_LLM_MAX_TOKENS',
    kind: 'int',
    labelKey: 'settings.fields.maxTokens',
    placeholder: '4096',
    helpKey: 'settings.help.maxTokens',
  },
  {
    key: 'AURA_MODEL_CONTEXT_WINDOW',
    kind: 'int',
    labelKey: 'settings.fields.contextWindow',
    placeholder: '1000000',
    helpKey: 'settings.help.contextWindow',
  },
  {
    key: 'AURA_MODEL_MAX_OUTPUT_TOKENS',
    kind: 'int',
    labelKey: 'settings.fields.maxOutputTokens',
    placeholder: '32768',
    helpKey: 'settings.help.maxOutputTokens',
  },
  // A percentage, not a token count: it is the share of the window a conversation may
  // spend replaying itself verbatim before the older rounds are condensed. Empty means
  // the backend default (50).
  {
    key: 'AURA_CONTEXT_COMPACTION_TRIGGER_PERCENT',
    kind: 'int',
    labelKey: 'settings.fields.compactionTrigger',
    placeholder: '50',
  },
  // The agent-loop budget (amendment #188): steps are LLM calls / tool rounds, not
  // tokens. Empty means the deployment env, then the built-in 25 / 300.
  {
    key: 'AURA_LOOP_MAX_STEPS',
    kind: 'int',
    labelKey: 'settings.spending.steps',
    placeholder: '25',
    helpKey: 'settings.spending.stepsHelp',
  },
  {
    key: 'AURA_LOOP_MAX_WALLCLOCK_SEC',
    kind: 'int',
    labelKey: 'settings.spending.time',
    placeholder: '300',
    helpKey: 'settings.spending.timeHelp',
  },
  // A tool call still running after the first is moved out of the turn, not stopped, and
  // bounded by the second (prd.md §15). Both are live like the two above.
  {
    key: 'AURA_LOOP_BACKGROUND_AFTER_SEC',
    kind: 'int',
    labelKey: 'settings.fields.loopBackgroundAfter',
    placeholder: '60',
    helpKey: 'settings.help.loopBackgroundAfter',
  },
  {
    key: 'AURA_LOOP_BACKGROUND_MAX_SEC',
    kind: 'int',
    labelKey: 'settings.fields.loopBackgroundMax',
    placeholder: '1800',
    helpKey: 'settings.help.loopBackgroundMax',
  },
];

export const EMBEDDING_SETTINGS: readonly SettingDef[] = [
  { key: 'AURA_EMBED_BASE_URL', kind: 'string', labelKey: 'settings.fields.embedBaseUrl' },
  {
    key: 'AURA_EMBED_CLOUD_BASE_URL',
    kind: 'string',
    labelKey: 'settings.fields.embedCloudBaseUrl',
    placeholder: 'https://embeddings.example',
  },
  { key: 'AURA_EMBED_MODEL', kind: 'string', labelKey: 'settings.fields.embedModel' },
  // A manual endpoint's own key: the services key is OpenRouter's and never goes to a URL the
  // admin typed. It is not a route key, so it is saved as its own row and is live at once.
  {
    key: 'AURA_EMBED_CLOUD_API_KEY',
    kind: 'string',
    secret: true,
    labelKey: 'settings.fields.embedCloudApiKey',
    helpKey: 'settings.help.embedCloudApiKey',
  },
];

// Empty is the local sidecar, 'off' is off, anything else is an OpenRouter model id. The sidecar's
// address is the installer's: no row names it.
export const DECIDE_MODEL_SETTING: SettingDef = {
  key: 'AURA_DECIDE_MODEL',
  kind: 'string',
  labelKey: 'decideRoute.model',
};

export const BACKEND_SETTINGS: readonly SettingDef[] = [
  ...EMBEDDING_SETTINGS,
  DECIDE_MODEL_SETTING,
  {
    key: 'AURA_STT_CLOUD_MODEL',
    kind: 'string',
    labelKey: 'settings.fields.sttCloudModel',
    plainLabelKey: 'settings.modelsPage.listening',
  },
  {
    key: 'AURA_TTS_MODEL',
    kind: 'string',
    labelKey: 'settings.fields.ttsModel',
    plainLabelKey: 'settings.modelsPage.voice',
  },
  {
    key: 'AURA_TTS_CLOUD_VOICE',
    kind: 'string',
    labelKey: 'settings.fields.ttsCloudVoice',
    plainLabelKey: 'settings.modelsPage.timbre',
  },
];

export const ALL_SETTINGS: readonly SettingDef[] = [
  ...PRIMARY_SETTINGS,
  ...ROUTING_SETTINGS,
  ...TOKEN_SETTINGS,
  ...BACKEND_SETTINGS,
];

/** The rows of the backends pane that the settings keep on Models. */
export const SPEECH_KEYS: ReadonlySet<SettingsKey> = new Set([
  'AURA_STT_CLOUD_MODEL',
  'AURA_TTS_MODEL',
  'AURA_TTS_CLOUD_VOICE',
]);

/** The rows of the first run's model form that the settings keep on Spending and limits. */
export const SPENDING_ONLY_KEYS: ReadonlySet<SettingsKey> = new Set([
  SERVICES_CAP_SETTING.key,
  MANAGEMENT_KEY_SETTING.key,
]);

// What each of the settings' pages writes, in the order it writes: no key is on two of them.
export const SPENDING_SCOPE: readonly SettingDef[] = [
  SERVICES_CAP_SETTING,
  MANAGEMENT_KEY_SETTING,
  ...TOKEN_SETTINGS,
];
export const MODELS_SCOPE: readonly SettingDef[] = [
  ...PRIMARY_SETTINGS.filter((def) => !SPENDING_ONLY_KEYS.has(def.key)),
  ...ROUTING_SETTINGS,
  ...BACKEND_SETTINGS.filter((def) => SPEECH_KEYS.has(def.key)),
];
export const SERVICES_SCOPE: readonly SettingDef[] = [...EMBEDDING_SETTINGS, DECIDE_MODEL_SETTING];
/** The first run's model form, whole. */
export const FIRST_RUN_SCOPE: readonly SettingDef[] = [...PRIMARY_SETTINGS, ...ROUTING_SETTINGS];

function isLocalBaseURL(value: string): boolean {
  const normalized = value.trim().toLowerCase();
  return (
    normalized !== '' && normalized !== OPENROUTER_BASE_URL && !normalized.includes('openrouter.ai')
  );
}

function isOllamaBaseURL(value: string): boolean {
  try {
    const parsed = new URL(value.trim());
    return parsed.port === '11434' || parsed.hostname.toLowerCase() === 'ollama';
  } catch {
    return false;
  }
}

export type ProviderChoice = 'cloud' | 'local' | 'ollama' | 'chatgpt' | 'claude';

/** One routing button: which provider it selects and the route to fall back on. */
export interface ProviderOption {
  readonly id: ProviderChoice;
  readonly provider: string;
  readonly labelKey: string;
  /** The words of the settings' pages, where they differ from the first run's. */
  readonly plainLabelKey?: string;
  /** Last-resort route, used ONLY for a provider that has never been saved or booted. */
  readonly fallbackBaseURL: string;
  readonly fallbackModel: string;
}

export const PROVIDER_OPTIONS: readonly ProviderOption[] = [
  {
    id: 'cloud',
    provider: CLOUD_PROVIDER,
    labelKey: 'settings.provider.cloud',
    plainLabelKey: 'settings.modelsPage.serviceOnline',
    fallbackBaseURL: OPENROUTER_BASE_URL,
    fallbackModel: OPENROUTER_MODEL,
  },
  {
    id: 'local',
    provider: LOCAL_PROVIDER,
    labelKey: 'settings.provider.local',
    plainLabelKey: 'settings.modelsPage.onComputer',
    fallbackBaseURL: LOCAL_BASE_URL,
    fallbackModel: LOCAL_MODEL,
  },
  {
    id: 'ollama',
    provider: OLLAMA_PROVIDER,
    labelKey: 'settings.provider.ollama',
    fallbackBaseURL: OLLAMA_BASE_URL,
    fallbackModel: OLLAMA_MODEL,
  },
  {
    id: 'chatgpt',
    provider: CHATGPT_PROVIDER,
    labelKey: 'settings.provider.chatgpt',
    fallbackBaseURL: CHATGPT_BASE_URL,
    fallbackModel: '',
  },
  {
    id: 'claude',
    provider: CLAUDE_PROVIDER,
    labelKey: 'settings.provider.claude',
    fallbackBaseURL: CLAUDE_BASE_URL,
    fallbackModel: '',
  },
];

// The routes whose endpoint the daemon refuses to move: the button writes this URL and the
// pane hides the base URL field.
export const FIXED_BASE_URLS: Partial<Readonly<Record<ProviderChoice, string>>> = {
  chatgpt: CHATGPT_BASE_URL,
  claude: CLAUDE_BASE_URL,
};

/** The route a provider button writes into the form. */
export interface ResolvedRoute {
  readonly baseURL: string;
  readonly model: string;
  /** Where it came from, so the panel can say whether the operator is seeing a real route. */
  readonly source: 'stored' | 'loaded' | 'fallback';
}

// routeForProvider answers "what was this provider last pointed at". The stored row wins
// because it is what that provider actually ran with; the route the panel LOADED is the
// second source, so a daemon whose route comes from the environment and has never been
// saved still restores its real endpoint; the compiled-in constant is the last resort and
// only ever reached by a provider nobody has configured on this deployment.
export function routeForProvider(
  target: ProviderOption,
  stored: readonly LLMProviderRoute[],
  loaded: { readonly provider: string; readonly baseURL: string; readonly model: string },
): ResolvedRoute {
  const row = stored.find((route) => route.provider.trim().toLowerCase() === target.provider);
  if (row !== undefined && row.base_url.trim() !== '' && row.model.trim() !== '') {
    return { baseURL: row.base_url.trim(), model: row.model.trim(), source: 'stored' };
  }
  if (
    resolveProvider(loaded.provider, loaded.baseURL) === target.id &&
    loaded.baseURL.trim() !== '' &&
    loaded.model.trim() !== ''
  ) {
    return { baseURL: loaded.baseURL.trim(), model: loaded.model.trim(), source: 'loaded' };
  }
  return { baseURL: target.fallbackBaseURL, model: target.fallbackModel, source: 'fallback' };
}

// resolveProvider decides which routing button reads as active. The stored provider is
// authoritative because it is what the daemon actually boots with; the URL heuristic is
// only the fallback for a deployment whose row was never written.
export function resolveProvider(storedProvider: string, baseURL: string): ProviderChoice {
  const normalized = storedProvider.trim().toLowerCase();
  if (normalized === CHATGPT_PROVIDER) return 'chatgpt';
  if (normalized === CLAUDE_PROVIDER) return 'claude';
  if (normalized === OLLAMA_PROVIDER) return 'ollama';
  if (normalized === LOCAL_PROVIDER) return 'local';
  if (normalized === CLOUD_PROVIDER) return 'cloud';
  if (isOllamaBaseURL(baseURL)) return 'ollama';
  return isLocalBaseURL(baseURL) ? 'local' : 'cloud';
}

// A group is one settings pane: the fields it renders plus any key it must dirty-track
// without rendering. Route buttons edit AURA_LLM_PROVIDER, so a routing pane that did
// not track it would save a base URL and leave the
// previous provider's adapter serving the new endpoint.
export type ModelSettingsGroup = 'routing' | 'backends';

export interface ModelSettingsGroupDef {
  readonly id: ModelSettingsGroup;
  readonly labelId: string;
  readonly headingKey: string;
  readonly bodyKey: string;
  readonly fields: readonly SettingDef[];
  readonly tracked: readonly SettingDef[];
}

export const MODEL_SETTINGS_GROUPS: readonly ModelSettingsGroupDef[] = [
  {
    id: 'routing',
    labelId: 'runtime-model-routing',
    headingKey: 'settings.modelRouting.heading',
    bodyKey: 'settings.modelRouting.body',
    fields: PRIMARY_SETTINGS,
    tracked: ROUTING_SETTINGS,
  },
  {
    id: 'backends',
    labelId: 'runtime-backends',
    headingKey: 'settings.backends.heading',
    bodyKey: 'settings.backends.body',
    fields: BACKEND_SETTINGS,
    tracked: [],
  },
];
