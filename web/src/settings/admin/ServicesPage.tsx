import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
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
import type { ModelCatalogState } from '../useModelCatalog';
import { SIDECARS_QUERY_KEY } from '../sidecarsApi';
import { useRowFormat } from '../useMediaPickers';
import { SecretRow } from './SecretRow';
import { SettingsForm } from './SettingsForm';
import { TechnicalNames } from './TechnicalNames';

const ENDPOINT_KEY = SERVICES_SCOPE.filter((def) => def.secret);

/** Where memory's search and the documents' decision model run now: what is stored, not what is being
 * edited. An empty model is Aura's own computer, where it has one for the documents: until the daemon
 * has said whether it does, nothing is claimed. */
function routes(loaded: LoadedState, decisions: ModelCatalogState<unknown>) {
  const decide = (loaded.initial.AURA_DECIDE_MODEL ?? '').trim();
  const unread = decisions.status === 'error' ? 'state.check' : 'state.checking';
  const here =
    decisions.localSidecar === undefined
      ? unread
      : decisions.localSidecar
        ? 'route.here'
        : 'route.off';
  return {
    memory: (loaded.initial.AURA_EMBED_MODEL ?? '').trim() === '' ? 'route.here' : 'route.online',
    documents: decide === '' ? here : decide === DECIDE_OFF ? 'route.off' : 'route.online',
  };
}

/** What runs for Aura, and where. */
export function ServicesPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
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
  const unsaved = pending || settings.dirtyKeys.length > 0;
  const used = loaded === undefined ? undefined : routes(loaded, decisions);
  // Aura came back and the page was kept: the services restarted with it.
  const stayed = () => {
    void settings.rereadRestart();
    void queryClient.invalidateQueries({ queryKey: SIDECARS_QUERY_KEY });
  };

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
              value={t(`settings.servicesPage.${used.memory}`)}
            />
            <ValueRow
              label={t('settings.servicesPage.documents')}
              value={t(`settings.servicesPage.${used.documents}`)}
            />
          </SettingsCard>
          {loaded.restartSupported ? (
            <SettingsCard>
              <RestartAuraControl row onStayed={stayed} unsaved={unsaved} />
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
              onApplied={(route) => void settings.routeApplied(route)}
              onStayed={stayed}
              unsaved={unsaved}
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
