import { Cloud, Cpu, Feather, RefreshCw, Save, Server, Sparkles } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Spinner } from '../components/Spinner';
import { SettingsFields, type PickerBindings } from './SettingField';
import { RouteToggle } from './RouteToggle';
import { RestartAuraControl } from './RestartAuraControl';
import { ChatGPTPlanConnection } from './ChatGPTPlanConnection';
import { heldSaveKey, useModelSettings, type SaveOutcome } from './modelSettingsState';
import { useMediaPickers } from './useMediaPickers';
import { useModelRoute } from './admin/useModelRoute';
import {
  FIRST_RUN_SCOPE,
  FIXED_BASE_URLS,
  PRIMARY_SETTINGS,
  PROVIDER_OPTIONS,
  type ProviderChoice,
  type SettingDef,
} from './modelSettingsDefs';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';

// The icon is presentation, so it lives here rather than in the shared route definitions.
// Claude's is a generic glyph: Anthropic's trademark terms keep its logo out of the product.
const PROVIDER_ICONS: Record<ProviderChoice, typeof Cloud> = {
  cloud: Cloud,
  local: Cpu,
  ollama: Server,
  chatgpt: Sparkles,
  claude: Feather,
};

interface FirstRunModelFormProps {
  readonly onComplete?: (outcome?: SaveOutcome) => void | Promise<void>;
  readonly saveLabel?: string;
  readonly skipLabel?: string;
  /** Whether Skip shows beside Save; the first-run route step hides it while the route is required. */
  readonly skippable?: boolean;
}

/** The model's route as the first run asks for it. The settings have pages of their own. */
export function FirstRunModelForm({
  onComplete,
  saveLabel,
  skipLabel,
  skippable = true,
}: FirstRunModelFormProps) {
  const { t } = useTranslation();
  const settings = useModelSettings(FIRST_RUN_SCOPE);
  const {
    loaded,
    loadStatus,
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
  } = settings;
  const route = useModelRoute(settings);
  const { provider } = route;
  // Image and video list from OpenRouter whatever the chat route is.
  const media = useMediaPickers(loaded, setValue, { speech: false, plain: false });

  if (loadStatus === 'loading') {
    return (
      <div role="status" className="grid min-h-40 place-items-center text-sm text-text-muted">
        {t('settings.loading')}
      </div>
    );
  }

  if (loadStatus === 'error' || loaded === undefined) {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          <span>{t('settings.error')}</span>
          <Button type="button" variant="outline" onClick={() => void reload()} className="mt-3">
            <RefreshCw aria-hidden="true" />
            {t('settings.actions.retry')}
          </Button>
        </AlertDescription>
      </Alert>
    );
  }

  const saveButtonLabel =
    onComplete !== undefined && dirtyKeys.length === 0
      ? t('settings.actions.continue')
      : (saveLabel ?? t('settings.actions.save'));
  const pickers: PickerBindings = {
    ...media.pickers,
    AURA_LLM_MODEL: { ...route.picker, formatRow: media.formatRow },
  };
  // A fixed endpoint has no base URL to edit, and the house key belongs to the Claude route.
  const shown = (def: SettingDef) =>
    !(FIXED_BASE_URLS[provider] !== undefined && def.key === 'AURA_LLM_BASE_URL') &&
    (def.key !== 'ANTHROPIC_API_KEY' || provider === 'claude');

  const held = saved === undefined ? undefined : heldSaveKey(saved);
  // As on the pages: "saved" is not said over text typed since, a held route excepted.
  const said = saved !== undefined && (held !== undefined || dirtyKeys.length === 0);
  const failure =
    saveError !== undefined
      ? t('settings.saveError', { message: saveError })
      : resetError === undefined
        ? undefined
        : t(resetError.restored ? 'settings.form.rereadError' : 'settings.saveError', {
            message: resetError.message,
          });

  return (
    <div className="flex flex-col gap-7">
      <section aria-labelledby="runtime-model-routing" className="flex flex-col gap-4">
        <div className="flex flex-col gap-2">
          <h2 id="runtime-model-routing" className="text-[20px] font-semibold text-text">
            {t('settings.modelRouting.heading')}
          </h2>
          <p className="max-w-3xl text-[15.5px] leading-relaxed text-text-muted">
            {t('settings.modelRouting.body')}
          </p>
        </div>
        <RouteToggle
          label={t('settings.provider.label')}
          value={provider}
          options={PROVIDER_OPTIONS.map((option) => ({
            id: option.id,
            label: t(option.labelKey),
            icon: PROVIDER_ICONS[option.id],
          }))}
          onChange={route.choose}
        />
        {provider === 'chatgpt' ? (
          <ChatGPTPlanConnection onConnectionChange={route.setChatGPTReady} />
        ) : null}
        <SettingsFields
          defs={PRIMARY_SETTINGS.filter(shown)}
          loaded={loaded}
          resetting={resetting}
          onValueChange={setValue}
          onReset={(key) => void resetSetting(key)}
          pickers={pickers}
        />
      </section>

      {loaded.restartRequired ? (
        <div
          role="note"
          className="rounded-md border border-warning bg-warning/10 px-4 py-3 text-[13px] text-warning"
        >
          {loaded.restartKeys.length > 0
            ? t('settings.restartRequiredFor', { keys: loaded.restartKeys.join(', ') })
            : t('settings.restartRequired')}
          {loaded.restartSupported ? <RestartAuraControl ask={false} /> : null}
        </div>
      ) : null}

      {said ? (
        <div
          role="status"
          className="rounded-md border border-success bg-success/10 px-4 py-3 text-[13px] text-success"
        >
          {t(held ?? 'settings.saved')}
        </div>
      ) : null}

      {failure === undefined ? null : (
        // role="alert" rather than "status": a save the operator believes succeeded but did
        // not is worth interrupting for, and it carries the server's own reason so the
        // rejected value can actually be corrected.
        <div
          role="alert"
          className="rounded-md border border-danger bg-danger/10 px-4 py-3 text-[13px] text-danger"
        >
          {failure}
        </div>
      )}

      <div className="flex flex-wrap items-center gap-2 border-t border-border pt-5">
        <Button
          type="button"
          disabled={saving || resetting !== undefined || route.blocked}
          aria-busy={saving}
          onClick={() => {
            const { afterSave } = route;
            void save(onComplete, route.held).then(afterSave);
          }}
        >
          {saving ? <Spinner /> : <Save aria-hidden="true" />}
          {saveButtonLabel}
        </Button>
        {onComplete !== undefined && skippable ? (
          <Button
            type="button"
            variant="outline"
            disabled={saving}
            onClick={() => void finish(onComplete)}
          >
            {skipLabel ?? t('settings.actions.skip')}
          </Button>
        ) : null}
      </div>
    </div>
  );
}
