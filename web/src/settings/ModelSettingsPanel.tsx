import { useMemo } from 'react';
import { Cloud, Cpu, Feather, RefreshCw, Save, Server, Sparkles } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Spinner } from '../components/Spinner';
import { SettingsFields, type PickerBindings } from './SettingField';
import { EmbeddingBackendControl } from './EmbeddingBackendControl';
import { DecideBackendControl } from './DecideBackendControl';
import { EmbeddingSpacePanel } from './EmbeddingSpacePanel';
import { RouteToggle } from './RouteToggle';
import { RestartAuraControl } from './RestartAuraControl';
import { SidecarStatus } from './SidecarStatus';
import { ChatGPTPlanConnection } from './ChatGPTPlanConnection';
import { heldSaveKey, useModelSettings, type SaveOutcome } from './modelSettingsState';
import { useMediaPickers } from './useMediaPickers';
import { useModelRoute } from './admin/useModelRoute';
import { useMediaModelCatalog } from './useMediaModelCatalog';
import {
  MODEL_SETTINGS_GROUPS,
  FIXED_BASE_URLS,
  PROVIDER_OPTIONS,
  type ModelSettingsGroup,
  type ProviderChoice,
  type SettingDef,
  type SettingsKey,
} from './modelSettingsDefs';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

// The icon is presentation, so it lives here rather than in the shared route definitions.
// Claude's is a generic glyph: Anthropic's trademark terms keep its logo out of the product.
const PROVIDER_ICONS: Record<ProviderChoice, typeof Cloud> = {
  cloud: Cloud,
  local: Cpu,
  ollama: Server,
  chatgpt: Sparkles,
  claude: Feather,
};

interface ModelSettingsPanelProps {
  readonly className?: string;
  /**
   * Which runtime groups this panel renders and may write. The settings mount one group
   * per pane, so each pane is one form with one save button; the first-run route step mounts
   * the routing group.
   */
  readonly groups: readonly ModelSettingsGroup[];
  /** Rows of those groups that another page of the settings owns: neither shown nor written. */
  readonly omit?: ReadonlySet<SettingsKey>;
  readonly onComplete?: (outcome?: SaveOutcome) => void | Promise<void>;
  readonly saveLabel?: string;
  readonly skipLabel?: string;
  /** Whether Skip shows beside Save; the first-run route step hides it while the route is required. */
  readonly skippable?: boolean;
}

export function ModelSettingsPanel({
  className,
  groups,
  omit,
  onComplete,
  saveLabel,
  skipLabel,
  skippable = true,
}: ModelSettingsPanelProps) {
  const { t } = useTranslation();
  const activeGroups = useMemo(
    () => MODEL_SETTINGS_GROUPS.filter((group) => groups.includes(group.id)),
    [groups],
  );
  const scope = useMemo(
    () =>
      activeGroups
        .flatMap((group) => [...group.fields, ...group.tracked])
        .filter((def) => omit?.has(def.key) !== true),
    [activeGroups, omit],
  );
  const settings = useModelSettings(scope);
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
  // Every picker below lists from OpenRouter whatever the chat route is: generation, cloud
  // speech and cloud embeddings all run there. Only the pane on screen asks for its lists.
  const backendsEnabled = loaded !== undefined && groups.includes('backends');
  const media = useMediaPickers(loaded, setValue, {
    generation: groups.includes('routing'),
    speech: groups.includes('backends') && omit?.has('AURA_TTS_MODEL') !== true,
    plain: false,
  });
  const embeddingCatalog = useMediaModelCatalog('embeddings', backendsEnabled);
  const decisionCatalog = useMediaModelCatalog('decisions', backendsEnabled);

  if (loadStatus === 'loading') {
    return (
      <div
        role="status"
        className={cn('grid min-h-40 place-items-center text-sm text-text-muted', className)}
      >
        {t('settings.loading')}
      </div>
    );
  }

  if (loadStatus === 'error' || loaded === undefined) {
    return (
      <Alert variant="destructive" className={className}>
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
  const { formatRow } = media;
  // Empty is the LOCAL embedding sidecar, exactly as it is for STT and TTS: the model is the
  // whole local-versus-cloud switch, and AURA_EMBED_BASE_URL never names a cloud one.
  const embeddingPicker = { catalog: embeddingCatalog, formatRow, emptyOption: media.local };
  const decidePicker = { catalog: decisionCatalog, formatRow, allowCustom: false };
  const pickers: PickerBindings = {
    ...media.pickers,
    AURA_LLM_MODEL: { ...route.picker, formatRow },
    AURA_EMBED_MODEL: embeddingPicker,
    AURA_DECIDE_MODEL: decidePicker,
  };
  // A fixed endpoint has no base URL to edit, the house key belongs to the Claude route, and the
  // cloud voice row shows only once a cloud TTS model is chosen.
  const shown = (def: SettingDef) =>
    omit?.has(def.key) !== true &&
    !(FIXED_BASE_URLS[provider] !== undefined && def.key === 'AURA_LLM_BASE_URL') &&
    (def.key !== 'ANTHROPIC_API_KEY' || provider === 'claude') &&
    (def.key !== 'AURA_TTS_CLOUD_VOICE' || (loaded.values.AURA_TTS_MODEL ?? '').trim() !== '');
  // Only the pane that draws the route holds it back.
  const holdRoute = groups.includes('routing') && route.held;
  const routeBlocked = groups.includes('routing') && route.blocked;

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
    <div className={cn('flex flex-col gap-7', className)}>
      {activeGroups.map((group, index) => (
        <section
          key={group.id}
          aria-labelledby={group.labelId}
          className={cn('flex flex-col gap-4', index > 0 && 'border-t border-border pt-6')}
        >
          <div className="flex flex-col gap-2">
            <h2 id={group.labelId} className="text-[20px] font-semibold text-text">
              {t(group.headingKey)}
            </h2>
            <p className="max-w-3xl text-[15.5px] leading-relaxed text-text-muted">
              {t(group.bodyKey)}
            </p>
          </div>

          {group.id === 'routing' ? (
            <>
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
            </>
          ) : null}

          {group.id === 'backends' ? (
            <>
              <EmbeddingBackendControl
                loaded={loaded}
                onValueChange={setValue}
                modelPicker={embeddingPicker}
              />
              <EmbeddingSpacePanel />
              <DecideBackendControl
                loaded={loaded}
                onValueChange={setValue}
                modelPicker={decidePicker}
              />
              <SettingsFields
                defs={group.fields.filter(
                  (def) =>
                    !def.key.startsWith('AURA_EMBED_') &&
                    def.key !== 'AURA_DECIDE_MODEL' &&
                    shown(def),
                )}
                loaded={loaded}
                resetting={resetting}
                onValueChange={setValue}
                onReset={(key) => void resetSetting(key)}
                pickers={pickers}
              />
              <SidecarStatus />
            </>
          ) : (
            <SettingsFields
              defs={group.fields.filter(shown)}
              loaded={loaded}
              resetting={resetting}
              onValueChange={setValue}
              onReset={(key) => void resetSetting(key)}
              pickers={pickers}
            />
          )}
        </section>
      ))}

      {loaded.restartRequired ? (
        <div
          role="note"
          className="rounded-md border border-warning bg-warning/10 px-4 py-3 text-[13px] text-warning"
        >
          {loaded.restartKeys.length > 0
            ? t('settings.restartRequiredFor', { keys: loaded.restartKeys.join(', ') })
            : t('settings.restartRequired')}
          {loaded.restartSupported ? <RestartAuraControl /> : null}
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
          disabled={saving || resetting !== undefined || routeBlocked}
          aria-busy={saving}
          onClick={() => {
            const { afterSave } = route;
            void save(onComplete, holdRoute).then(afterSave);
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
