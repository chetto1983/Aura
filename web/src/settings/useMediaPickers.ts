import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';
import { useMediaModelCatalog } from './useMediaModelCatalog';
import type { ModelCatalogState } from './useModelCatalog';
import type { MediaCatalogModel, ModelRow, VoiceCatalogModel } from './mediaModelCatalog';
import { modelRowMeta, type MediaLabels, type NumberWords } from './mediaModelCatalogFormat';
import { formatCount, formatPrice, formatUsd } from './formatNumber';
import type { LoadedState } from './modelSettingsState';
import type { PickerBindings } from './SettingField';
import type { SettingsKey } from './modelSettingsDefs';

/** The settings pages' numbers, in the reader's language and with no technician's word. */
function plainNumbers(t: TFunction, language: string): NumberWords {
  const words = 'settings.modelsPage.picker';
  return {
    context: (tokens) => t(`${words}.context`, { size: formatCount(tokens, language) }),
    rate: (perMillion) => formatUsd(perMillion, language),
    price: (usd) => formatPrice(usd, language),
    perImage: (price) => t(`${words}.perImage`, { price }),
    perSecond: (price) => t(`${words}.perSecond`, { price }),
  };
}

function mediaLabels(t: TFunction, plain: boolean, language: string): MediaLabels {
  return {
    ...(plain ? { numbers: plainNumbers(t, language) } : {}),
    references: (max) => t('settings.models.references', { count: max }),
    duration: (min, max) =>
      t('settings.models.seconds', {
        range: min === max ? String(min) : `${String(min)}–${String(max)}`,
      }),
    imageToVideo: t('settings.models.imageToVideo'),
    imageTokens: (price) =>
      t(plain ? 'settings.modelsPage.picker.imageUnits' : 'settings.models.imageTokens', { price }),
  };
}

function voiceCatalog(
  catalog: ModelCatalogState<MediaCatalogModel>,
  modelID: string,
): ModelCatalogState<ModelRow> {
  const model = catalog.models.find(
    (row): row is VoiceCatalogModel => row.kind === 'speech' && row.id === modelID,
  );
  return {
    ...catalog,
    models: (model?.voices ?? []).map((id) => ({ kind: 'speech', id, has_price: false })),
  };
}

/** How a model list writes its rows, on a settings page (`plain`) or on the first run. */
export function useRowFormat(plain: boolean) {
  const { t, i18n } = useTranslation();
  const labels = mediaLabels(t, plain, i18n.language);
  return (row: ModelRow, freeLabel: string) => modelRowMeta(row, freeLabel, labels);
}

/** The pickers of the image, video, listening, voice and timbre rows, over OpenRouter's lists
 * whatever the chat route is. Only the rows on screen ask for their lists. */
export function useMediaPickers(
  loaded: LoadedState | undefined,
  setValue: (key: SettingsKey, value: string) => void,
  shown: { readonly speech: boolean; readonly plain: boolean },
) {
  const { t } = useTranslation();
  const { plain } = shown;
  const formatRow = useRowFormat(plain);
  const imageCatalog = useMediaModelCatalog('image', loaded !== undefined);
  const videoCatalog = useMediaModelCatalog('video', loaded !== undefined);
  const transcriptionCatalog = useMediaModelCatalog(
    'transcription',
    loaded !== undefined && shown.speech,
  );
  const speechCatalog = useMediaModelCatalog('speech', loaded !== undefined && shown.speech);
  // Empty is the local sidecar: the model is the whole local-versus-cloud switch.
  const local = plain
    ? { label: t('settings.modelsPage.onComputer') }
    : {
        label: t('settings.models.useLocalSidecar'),
        description: t('settings.models.useLocalSidecarDescription'),
      };
  const speech = (key: SettingsKey) => ({
    formatRow,
    emptyOption: local,
    ...(plain && (loaded?.values[key] ?? '') !== ''
      ? { hint: t('settings.modelsPage.online') }
      : {}),
  });
  const selectTTSModel = (modelID: string) => {
    setValue('AURA_TTS_MODEL', modelID);
    if (modelID === '') {
      setValue('AURA_TTS_CLOUD_VOICE', '');
      return;
    }
    const model = speechCatalog.models.find(
      (row): row is VoiceCatalogModel => row.kind === 'speech' && row.id === modelID,
    );
    const voices = model?.voices ?? [];
    const currentVoice = loaded?.values.AURA_TTS_CLOUD_VOICE ?? '';
    if (!voices.includes(currentVoice)) setValue('AURA_TTS_CLOUD_VOICE', voices[0] ?? '');
  };
  const pickers: PickerBindings = {
    AURA_IMAGE_MODEL: { catalog: imageCatalog, formatRow },
    AURA_VIDEO_MODEL: { catalog: videoCatalog, formatRow },
    AURA_STT_CLOUD_MODEL: { catalog: transcriptionCatalog, ...speech('AURA_STT_CLOUD_MODEL') },
    AURA_TTS_MODEL: {
      catalog: speechCatalog,
      ...speech('AURA_TTS_MODEL'),
      onValueChange: selectTTSModel,
    },
    AURA_TTS_CLOUD_VOICE: {
      catalog: voiceCatalog(speechCatalog, loaded?.values.AURA_TTS_MODEL ?? ''),
      formatRow,
    },
  };
  return { pickers, formatRow, local };
}
