import { useTranslation } from 'react-i18next';
import { ChatGPTPlanConnection } from '../ChatGPTPlanConnection';
import {
  FIXED_BASE_URLS,
  MODELS_SCOPE,
  PROVIDER_OPTIONS,
  settingsIn,
  type SettingDef,
  type SettingsKey,
} from '../modelSettingsDefs';
import { useModelSettings, type LoadedState } from '../modelSettingsState';
import { RestartAuraControl } from '../RestartAuraControl';
import { SettingsFields, type PickerBindings } from '../SettingField';
import { SettingsNotice } from '../SettingsNotice';
import {
  CardBlock,
  ChoiceRows,
  DetailsRow,
  SettingsCard,
  TechnicalDetailsCard,
} from '../SettingsRows';
import { useMediaPickers } from '../useMediaPickers';
import { useModelRoute } from './useModelRoute';
import { SecretRow } from './SecretRow';
import { SettingsForm } from './SettingsForm';
import { TechnicalNames } from './TechnicalNames';

const scoped = (...keys: readonly SettingsKey[]) => settingsIn(MODELS_SCOPE, ...keys);

const CLAUDE_KEY = scoped('ANTHROPIC_API_KEY');
// Claude's key is restored only where its row is.
const OFF_CLAUDE: ReadonlySet<SettingsKey> = new Set(['ANTHROPIC_API_KEY']);
const MODEL = scoped('AURA_LLM_MODEL');
const ADDRESS = scoped('AURA_LLM_BASE_URL');
const ORDER = scoped('AURA_OPENROUTER_PROVIDER_SORT');
const MEDIA = scoped(
  'AURA_IMAGE_MODEL',
  'AURA_VIDEO_MODEL',
  'AURA_STT_CLOUD_MODEL',
  'AURA_TTS_MODEL',
);
const TIMBRE = scoped('AURA_TTS_CLOUD_VOICE');

/** A saved change to one of this page's rows waits for a restart. A daemon that names no row may
 * mean any of them. */
function waits(loaded: LoadedState): boolean {
  const { restartRequired, restartKeys } = loaded;
  return (
    restartRequired &&
    (restartKeys.length === 0 || restartKeys.some((key) => MODELS_SCOPE.some((d) => d.key === key)))
  );
}

/** Which models Aura uses, for the conversation and for images, video and voice. */
export function ModelsPage() {
  const { t } = useTranslation();
  const settings = useModelSettings(MODELS_SCOPE);
  const route = useModelRoute(settings);
  const { loaded, setValue } = settings;
  const media = useMediaPickers(loaded, setValue, {
    speech: true,
    plain: true,
  });
  const pickers: PickerBindings = {
    ...media.pickers,
    AURA_LLM_MODEL: { ...route.picker, formatRow: media.formatRow },
  };

  const fields = (defs: readonly SettingDef[]) =>
    loaded === undefined ? null : (
      <SettingsFields
        defs={defs}
        loaded={loaded}
        variant="plain"
        resetting={settings.resetting}
        onValueChange={setValue}
        pickers={pickers}
      />
    );
  const service = PROVIDER_OPTIONS.find((option) => option.id === route.provider);

  return (
    <>
      {loaded !== undefined && waits(loaded) ? (
        <SettingsNotice sentence={t('settings.modelsPage.waiting')}>
          {loaded.restartSupported ? (
            <RestartAuraControl
              onStayed={() => void settings.rereadRestart()}
              unsaved={settings.dirtyKeys.length > 0}
            />
          ) : (
            <p className="basis-full text-[0.9rem]">{t('settings.restart.byHand')}</p>
          )}
        </SettingsNotice>
      ) : null}
      <SettingsForm
        settings={settings}
        holdRoute={route.held}
        blocked={route.blocked}
        afterSave={route.afterSave}
      >
        <SettingsCard title={t('settings.modelsPage.conversation')}>
          <DetailsRow
            label={t('settings.modelsPage.service')}
            value={service === undefined ? null : t(service.plainLabelKey ?? service.labelKey)}
          >
            <ChoiceRows
              label={t('settings.modelsPage.service')}
              value={route.provider}
              options={PROVIDER_OPTIONS.map((option) => ({
                value: option.id,
                label: t(option.plainLabelKey ?? option.labelKey),
              }))}
              onChange={route.choose}
            />
          </DetailsRow>
          {route.provider === 'chatgpt' ? (
            <CardBlock>
              <ChatGPTPlanConnection onConnectionChange={route.setChatGPTReady} />
            </CardBlock>
          ) : null}
          {fields(MODEL)}
          {route.provider === 'claude'
            ? CLAUDE_KEY.map((def) => <SecretRow key={def.key} def={def} settings={settings} />)
            : null}
          {FIXED_BASE_URLS[route.provider] === undefined ? fields(ADDRESS) : null}
        </SettingsCard>
        <SettingsCard title={t('settings.modelsPage.media')}>
          {fields(MEDIA)}
          {(loaded?.values.AURA_TTS_MODEL ?? '') === '' ? null : fields(TIMBRE)}
        </SettingsCard>
        <TechnicalDetailsCard>
          {fields(ORDER)}
          <TechnicalNames
            defs={MODELS_SCOPE}
            settings={settings}
            noReset={route.provider === 'claude' ? undefined : OFF_CLAUDE}
          />
        </TechnicalDetailsCard>
      </SettingsForm>
    </>
  );
}
