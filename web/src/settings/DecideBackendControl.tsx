import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { SettingsFields, type PickerBinding } from './SettingField';
import { ChoiceRows } from './SettingsRows';
import { DECIDE_MODEL_SETTING, DECIDE_OFF, type SettingsKey } from './modelSettingsDefs';
import type { LoadedState } from './modelSettingsState';

interface DecideBackendControlProps {
  readonly loaded: LoadedState;
  readonly onValueChange: (key: SettingsKey, value: string) => void;
  readonly modelPicker: PickerBinding;
}

type DecideChoice = 'off' | 'local' | 'openrouter';

const LICENCE_URL =
  'https://huggingface.co/LiquidAI/d1-3B-GGUF/blob/bb1e436ea78eb96a3f1acb6da865f70c2fbeb563/LICENSE';

// The route is saved with the page, like any other row, and the route is read at each question:
// there is nothing to preview, apply or restart. An empty model is the local sidecar, which
// exists only where the installer put one; `false` is that answer, and an empty model is then the
// same as off. `undefined` is unknown (still loading, or OpenRouter unreachable, which is when the
// local model matters most) and never takes the local route away.
export function DecideBackendControl({
  loaded,
  onValueChange,
  modelPicker,
}: DecideBackendControlProps) {
  const { t } = useTranslation();
  const value = (loaded.values.AURA_DECIDE_MODEL ?? '').trim();
  const sidecar = modelPicker.catalog.localSidecar;
  // OpenRouter is chosen before its model is: until then nothing is written.
  const [choosingModel, setChoosingModel] = useState(false);

  const hosted = value !== '' && value !== DECIDE_OFF;
  const choice: DecideChoice =
    hosted || choosingModel
      ? 'openrouter'
      : value === DECIDE_OFF || sidecar === false
        ? 'off'
        : 'local';

  const write = (next: string) => {
    onValueChange('AURA_DECIDE_MODEL', next);
  };
  const choose = (next: DecideChoice) => {
    setChoosingModel(next === 'openrouter');
    if (next === 'off') write(DECIDE_OFF);
    if (next === 'local') write('');
  };
  const changeModel = (model: string) => {
    if (model.trim() === '') {
      setChoosingModel(false);
      write(sidecar === false ? DECIDE_OFF : '');
      return;
    }
    setChoosingModel(false);
    write(model);
  };
  // Clearing the model is a choice of its own: the route it falls back to is named, not guessed.
  // With no model yet there is nothing to clear, and the picker shows none as chosen.
  const picker: PickerBinding = {
    ...modelPicker,
    onValueChange: changeModel,
    ...(hosted
      ? {
          emptyOption: {
            label: t(sidecar === false ? 'decideRoute.useOff' : 'decideRoute.useLocal'),
          },
        }
      : {}),
  };
  // 'off' is a route, not a model: the picker must not show it as one.
  const pickerLoaded: LoadedState = {
    ...loaded,
    values: { ...loaded.values, AURA_DECIDE_MODEL: hosted ? value : '' },
  };

  return (
    <div className="flex flex-col py-3">
      <div className="flex flex-col gap-1 px-4">
        <h3 className="text-[0.95rem] font-medium text-text">{t('decideRoute.heading')}</h3>
        <p className="text-[0.9rem] leading-snug text-text-faint">{t('decideRoute.body')}</p>
      </div>
      <ChoiceRows
        label={t('decideRoute.label')}
        value={choice}
        options={[
          { value: 'off', label: t('decideRoute.off') },
          { value: 'local', label: t('decideRoute.local'), disabled: sidecar === false },
          { value: 'openrouter', label: t('decideRoute.openrouter') },
        ]}
        onChange={choose}
      />
      {sidecar === false ? (
        <p className="px-4 pt-2 text-[0.9rem] leading-snug text-text-faint">
          {t('decideRoute.localMissing')}
        </p>
      ) : null}
      {choice === 'local' ? (
        <p className="px-4 pt-2 text-[0.9rem] leading-snug text-text-faint">
          {t('decideRoute.localCaption')}{' '}
          <a
            href={LICENCE_URL}
            target="_blank"
            rel="noreferrer noopener"
            className="underline underline-offset-2"
          >
            {t('decideRoute.licence')}
          </a>
        </p>
      ) : null}
      {choice === 'openrouter' ? (
        <>
          <SettingsFields
            variant="plain"
            defs={[DECIDE_MODEL_SETTING]}
            loaded={pickerLoaded}
            resetting={undefined}
            onValueChange={onValueChange}
            pickers={{ AURA_DECIDE_MODEL: picker }}
          />
          <p className="px-4 text-[0.9rem] leading-snug text-text-faint">
            {t('decideRoute.openrouterCaption')}
          </p>
        </>
      ) : null}
    </div>
  );
}
