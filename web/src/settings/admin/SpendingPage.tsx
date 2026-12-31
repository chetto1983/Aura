import { useLayoutEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import { SPENDING_SCOPE, settingsIn, type SettingDef } from '../modelSettingsDefs';
import { useModelSettings } from '../modelSettingsState';
import { SettingsFields } from '../SettingField';
import { SettingsCard, TechnicalDetailsCard } from '../SettingsRows';
import { SpendByChat } from '../SpendByChat';
import { SpendFigures, SpendOverview } from '../SpendOverview';
import { SecretRow } from './SecretRow';
import { SettingsForm } from './SettingsForm';
import { TechnicalNames } from './TechnicalNames';

const CAP = settingsIn(SPENDING_SCOPE, 'AURA_OPENROUTER_SERVICES_CAP_USD');
const PER_ANSWER = settingsIn(SPENDING_SCOPE, 'AURA_LOOP_MAX_STEPS', 'AURA_LOOP_MAX_WALLCLOCK_SEC');
const RARE = SPENDING_SCOPE.filter(
  (def) => !def.secret && !CAP.includes(def) && !PER_ANSWER.includes(def),
);

/** What Aura spends, and the limits it works within. */
export function SpendingPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const settings = useModelSettings(SPENDING_SCOPE);
  const { loaded, saveError, dirtyKeys } = settings;

  // The server's refusal names no row: a limit edited in the closed card is shown with it, and in the
  // same paint.
  const technical = useRef<HTMLDivElement>(null);
  const rareRefused = saveError !== undefined && RARE.some((def) => dirtyKeys.includes(def.key));
  useLayoutEffect(() => {
    if (rareRefused) technical.current?.querySelector('details')?.setAttribute('open', '');
  }, [rareRefused]);

  const fields = (defs: readonly SettingDef[]) =>
    loaded === undefined ? null : (
      <SettingsFields
        defs={defs}
        loaded={loaded}
        variant="plain"
        resetting={settings.resetting}
        onValueChange={settings.setValue}
      />
    );

  return (
    <>
      <SpendOverview />
      <SpendByChat />
      {/* The spend is read with the stored key and caps. */}
      <SettingsForm
        settings={settings}
        afterSave={() =>
          void queryClient.invalidateQueries({ queryKey: ['admin', 'spend-overview'] })
        }
      >
        <SettingsCard>
          {fields(CAP)}
          {SPENDING_SCOPE.filter((def) => def.secret).map((def) => (
            <SecretRow key={def.key} def={def} settings={settings} />
          ))}
        </SettingsCard>
        <SettingsCard title={t('settings.spending.perAnswer')}>{fields(PER_ANSWER)}</SettingsCard>
        <div ref={technical}>
          <TechnicalDetailsCard>
            {fields(RARE)}
            <SpendFigures />
            <TechnicalNames defs={SPENDING_SCOPE} settings={settings} />
          </TechnicalDetailsCard>
        </div>
      </SettingsForm>
    </>
  );
}
