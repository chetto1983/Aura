import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useModelCatalog } from '../useModelCatalog';
import { isModelRouteKey, type ModelSettingsState } from '../modelSettingsState';
import {
  FIXED_BASE_URLS,
  PROVIDER_OPTIONS,
  resolveProvider,
  routeForProvider,
  type ProviderChoice,
} from '../modelSettingsDefs';
import type { PickerBinding } from '../SettingField';

/** The chat's route as a form edits it: which service is in use, how another is chosen, what its
 * model is picked from, and whether it can be saved. */
export function useModelRoute(settings: ModelSettingsState) {
  const { t } = useTranslation();
  const { loaded, routes, dirtyKeys, setValue } = settings;
  const values = loaded?.values ?? {};
  const initial = loaded?.initial ?? {};
  const baseURL = values.AURA_LLM_BASE_URL ?? '';
  // From resolveProvider rather than the raw row, so a deployment that never wrote
  // AURA_LLM_PROVIDER still reads as the service its address points at.
  const provider = resolveProvider(values.AURA_LLM_PROVIDER ?? '', baseURL);
  const [chatGPTReady, setChatGPTReady] = useState(false);
  const onForm = useRef(provider);
  useEffect(() => {
    onForm.current = provider;
  }, [provider]);
  const claudeKeyStored = loaded?.rows.ANTHROPIC_API_KEY?.has_value === true;
  const claudeKeyTyped = (values.ANTHROPIC_API_KEY ?? '').trim() !== '';
  // An account route lists exactly what the account may run, so a typed id is never offered, and
  // nothing is listed until the account is reachable: a connected ChatGPT plan, or a stored Claude
  // key (the daemon lists with the stored house key, never a typed one).
  const accountModels: Partial<Record<ProviderChoice, Partial<PickerBinding>>> = {
    chatgpt: {
      allowCustom: false,
      disabled: !chatGPTReady,
      noPriceLabel: t('settings.chatgpt.planUsage'),
    },
    claude: {
      allowCustom: false,
      disabled: !claudeKeyStored,
      noPriceLabel: t('settings.claude.priceUnknown'),
    },
  };
  const account = accountModels[provider];
  // The catalogue follows the FORM route, not the saved one, so the model list is the list
  // of the endpoint the operator is currently pointing at.
  const catalog = useModelCatalog(
    PROVIDER_OPTIONS.find((option) => option.id === provider)?.provider ?? '',
    baseURL,
    account?.disabled !== true,
  );
  const listed = catalog.models.some((model) => model.id === values.AURA_LLM_MODEL);
  // An account route waits for its account and a model it lists. Only the route waits: the rows
  // beside it still save, a typed Claude key among them, since replacing a refused key is how an
  // account the stored key cannot list is fixed.
  const held = account !== undefined && (account.disabled === true || !listed);

  function choose(next: ProviderChoice) {
    const option = PROVIDER_OPTIONS.find((candidate) => candidate.id === next);
    if (option === undefined || loaded === undefined) return;
    const saved = {
      provider: initial.AURA_LLM_PROVIDER ?? '',
      baseURL: initial.AURA_LLM_BASE_URL ?? '',
      model: initial.AURA_LLM_MODEL ?? '',
    };
    if (next !== provider) setChatGPTReady(false);
    // A key typed for Claude is not saved from a hidden field on another route.
    if (next !== 'claude') setValue('ANTHROPIC_API_KEY', '');
    // Back on the saved service, the form is as it was: nothing of the route counts as edited.
    if (next !== provider && next === resolveProvider(saved.provider, saved.baseURL)) {
      setValue('AURA_LLM_BASE_URL', saved.baseURL);
      setValue('AURA_LLM_MODEL', saved.model);
      setValue('AURA_LLM_PROVIDER', saved.provider);
      return;
    }
    // What this service was last saved or booted with; the compiled-in constant is only reached
    // by a service this deployment has never configured.
    const route = routeForProvider(option, routes, saved);
    setValue('AURA_LLM_BASE_URL', FIXED_BASE_URLS[next] ?? route.baseURL);
    setValue('AURA_LLM_MODEL', route.model);
    setValue('AURA_LLM_PROVIDER', option.provider);
  }

  return {
    provider,
    choose,
    picker: { catalog, ...account },
    held,
    /** Only the route is edited, and it cannot be saved yet. */
    blocked: held && dirtyKeys.every(isModelRouteKey),
    setChatGPTReady,
    /** A replaced key may list an account the old one could not: ask again rather than leave the
     * old key's refusal under the picker. A first key needs no call, the list starts once it is
     * stored. Read before the save, called once it has answered; on another service by then, the
     * old service's list is not asked for, which would cancel the new one's. */
    afterSave: () => {
      if (claudeKeyTyped && claudeKeyStored && onForm.current === provider) catalog.reload();
    },
  };
}
