import { useTranslation } from 'react-i18next';
import { DecideBackendControl } from '../DecideBackendControl';
import { EmbeddingBackendControl } from '../EmbeddingBackendControl';
import { embeddingRouteOf, sameEmbeddingRoute } from '../embeddingBackendState';
import { EmbeddingSpacePanel } from '../EmbeddingSpacePanel';
import { DECIDE_OFF, SERVICES_SCOPE } from '../modelSettingsDefs';
import { useModelSettings, type LoadedState } from '../modelSettingsState';
import { RestartAuraControl } from '../RestartAuraControl';
import { SettingsNotice } from '../SettingsNotice';
import { SettingsCard, TechnicalDetailsCard, ValueRow } from '../SettingsRows';
import { SidecarStatus } from '../SidecarStatus';
import { useMediaModelCatalog } from '../useMediaModelCatalog';
import { useRowFormat } from '../useMediaPickers';
import { SecretRow } from './SecretRow';
import { SettingsForm } from './SettingsForm';
import { TechnicalNames } from './TechnicalNames';

const ENDPOINT_KEY = SERVICES_SCOPE.filter((def) => def.secret);

/** Where memory's search and the mail's reading run now: what is stored, not what is being
 * edited. An empty model is Aura's own computer, where it has one for the mail. */
function routes(loaded: LoadedState, localDecider: boolean | undefined) {
  const decide = (loaded.initial.AURA_DECIDE_MODEL ?? '').trim();
  const here = localDecider === false ? 'off' : 'here';
  return {
    memory: (loaded.initial.AURA_EMBED_MODEL ?? '').trim() === '' ? 'here' : 'online',
    mail: decide === '' ? here : decide === DECIDE_OFF ? 'off' : 'online',
  };
}

/** What runs for Aura, and where. */
export function ServicesPage() {
  const { t } = useTranslation();
  const settings = useModelSettings(SERVICES_SCOPE);
  const { loaded, setValue } = settings;
  const formatRow = useRowFormat(true);
  const listed = loaded !== undefined;
  const embeddings = useMediaModelCatalog('embeddings', listed);
  const decisions = useMediaModelCatalog('decisions', listed);
  // The route has its own button, and counts as unsaved until it is pressed.
  const pending =
    loaded !== undefined &&
    !sameEmbeddingRoute(embeddingRouteOf(loaded.values), embeddingRouteOf(loaded.initial));
  const used = loaded === undefined ? undefined : routes(loaded, decisions.localSidecar);

  return (
    <SettingsForm settings={settings} pending={pending}>
      {loaded === undefined || used === undefined ? null : (
        <>
          {loaded.restartRequired ? (
            <SettingsNotice sentence={t('settings.modelsPage.waiting')}>
              {loaded.restartSupported ? null : (
                <p className="basis-full text-[0.9rem]">{t('settings.restart.byHand')}</p>
              )}
            </SettingsNotice>
          ) : null}
          <SettingsCard>
            <SidecarStatus />
            <ValueRow
              label={t('settings.servicesPage.memory')}
              value={t(`settings.servicesPage.route.${used.memory}`)}
            />
            <ValueRow
              label={t('settings.servicesPage.mail')}
              value={t(`settings.servicesPage.route.${used.mail}`)}
            />
          </SettingsCard>
          {loaded.restartSupported ? (
            <SettingsCard>
              <RestartAuraControl row onStayed={() => void settings.rereadRestart()} />
            </SettingsCard>
          ) : null}
          <TechnicalDetailsCard>
            <EmbeddingBackendControl
              loaded={loaded}
              onValueChange={setValue}
              modelPicker={{
                catalog: embeddings,
                formatRow,
                emptyOption: { label: t('settings.modelsPage.onComputer') },
              }}
              keyRow={ENDPOINT_KEY.map((def) => (
                <SecretRow key={def.key} def={def} settings={settings} />
              ))}
              onApplied={() => void settings.routeApplied()}
              onStayed={() => void settings.rereadRestart()}
            />
            <EmbeddingSpacePanel />
            <DecideBackendControl
              loaded={loaded}
              onValueChange={setValue}
              modelPicker={{ catalog: decisions, formatRow, allowCustom: false }}
            />
            <TechnicalNames defs={SERVICES_SCOPE} settings={settings} />
          </TechnicalDetailsCard>
        </>
      )}
    </SettingsForm>
  );
}
