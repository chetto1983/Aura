import { useState, type ReactNode } from 'react';
import { ScanSearch } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useQueryClient } from '@tanstack/react-query';
import { Spinner } from '../components/Spinner';
import { SettingsFields, type PickerBinding } from './SettingField';
import { ChoiceRows } from './SettingsRows';
import { EmbeddingRoutePreviewCard } from './EmbeddingRoutePreview';
import { useRestartWatch } from './useRestartWatch';
import { EMBEDDING_SETTINGS, type SettingDef, type SettingsKey } from './modelSettingsDefs';
import {
  embeddingBackendChoice,
  embeddingBackendValues,
  embeddingRouteOf,
  normalizeEmbeddingCloudBaseURL,
  sameEmbeddingRoute,
  type EmbeddingBackendChoice,
} from './embeddingBackendState';
import {
  EMBEDDING_SPACE_QUERY_KEY,
  EmbeddingRouteRejected,
  applyEmbeddingRoute,
  previewEmbeddingRoute,
  refusalText,
  type EmbeddingRoute,
  type EmbeddingRoutePreview,
} from './embeddingSpaceApi';
import type { LoadedState } from './modelSettingsState';
import { Button } from '@/components/ui/button';

interface EmbeddingBackendControlProps {
  readonly loaded: LoadedState;
  readonly onValueChange: (key: SettingsKey, value: string) => void;
  readonly modelPicker: PickerBinding;
  /** The manual endpoint's own key, drawn by the page that saves it. */
  readonly keyRow: ReactNode;
  /** This route was applied. */
  readonly onApplied: (route: EmbeddingRoute) => void;
  /** Aura restarted on it and the page was kept. */
  readonly onStayed: () => void;
  /** Something on the page would be lost, so the browser will ask before reloading. */
  readonly unsaved: boolean;
}

type ChangeStatus =
  'idle' | 'previewing' | 'applying' | 'restarting' | 'timedOut' | 'restartRequired';

function embeddingSetting(key: SettingsKey): SettingDef {
  const setting = EMBEDDING_SETTINGS.find((def) => def.key === key);
  if (setting === undefined) throw new Error(`missing embedding setting ${key}`);
  return setting;
}

const localBaseURL = embeddingSetting('AURA_EMBED_BASE_URL');
const cloudBaseURL = embeddingSetting('AURA_EMBED_CLOUD_BASE_URL');
const model = embeddingSetting('AURA_EMBED_MODEL');

function messageOf(err: unknown): string {
  return err instanceof Error && err.message.trim() !== '' ? err.message : String(err);
}

// The route is edited here but never saved with the page: a new route moves every stored
// vector into another space, so it is previewed, confirmed and applied on its own (spec §4),
// and the daemon restarts on it.
export function EmbeddingBackendControl({
  loaded,
  onValueChange,
  modelPicker,
  keyRow,
  onApplied,
  onStayed,
  unsaved,
}: EmbeddingBackendControlProps) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const configuredChoice = embeddingBackendChoice(
    loaded.values.AURA_EMBED_MODEL ?? '',
    loaded.values.AURA_EMBED_CLOUD_BASE_URL ?? '',
  );
  const persisted = JSON.stringify([
    loaded.initial.AURA_EMBED_MODEL ?? '',
    loaded.initial.AURA_EMBED_CLOUD_BASE_URL ?? '',
  ]);
  const [choice, setChoice] = useState<EmbeddingBackendChoice>(configuredChoice);
  // Re-derived during render rather than in an effect: a save rewrites the persisted route,
  // and setState in an effect would cascade a second render to show it.
  const [syncedFrom, setSyncedFrom] = useState(persisted);
  if (syncedFrom !== persisted) {
    setSyncedFrom(persisted);
    setChoice(configuredChoice);
  }

  const route = embeddingRouteOf(loaded.values);
  const routeKey = JSON.stringify(route);
  const changed = !sameEmbeddingRoute(route, embeddingRouteOf(loaded.initial));
  const [status, setStatus] = useState<ChangeStatus>('idle');
  const [error, setError] = useState<string | undefined>(undefined);
  // A preview describes one route: editing the route leaves it behind.
  const [preview, setPreview] = useState<{
    readonly key: string;
    readonly value: EmbeddingRoutePreview;
  }>();
  const current = preview?.key === routeKey ? preview.value : undefined;

  useRestartWatch({
    restarting: status === 'restarting',
    unsaved,
    onTimeout: () => {
      setStatus('timedOut');
    },
    onStayed: () => {
      setStatus('idle');
      onStayed();
    },
  });

  const manualURLMissing =
    choice === 'manual' && (loaded.values.AURA_EMBED_CLOUD_BASE_URL ?? '').trim() === '';
  const modelMissing = choice !== 'local' && (loaded.values.AURA_EMBED_MODEL ?? '').trim() === '';
  const valid = !manualURLMissing && !modelMissing;

  const choose = (next: EmbeddingBackendChoice) => {
    setChoice(next);
    for (const [key, value] of Object.entries(embeddingBackendValues(next))) {
      onValueChange(key as SettingsKey, value);
    }
    // The key's row goes with the choice: what was typed there must not be saved unseen.
    if (next !== 'manual') onValueChange('AURA_EMBED_CLOUD_API_KEY', '');
  };
  const changeModel = (value: string) => {
    onValueChange('AURA_EMBED_MODEL', value);
    if (choice === 'openrouter' && value.trim() === '') setChoice('local');
  };
  const picker: PickerBinding = { ...modelPicker, onValueChange: changeModel };

  async function runPreview() {
    setStatus('previewing');
    setError(undefined);
    // The old card goes with its tick: a confirmation holds for the numbers it was given on.
    setPreview(undefined);
    try {
      setPreview({ key: routeKey, value: await previewEmbeddingRoute(route) });
    } catch (err) {
      setError(t('embeddingRoute.previewFailed', { message: messageOf(err) }));
    } finally {
      setStatus('idle');
    }
  }

  async function apply() {
    if (current === undefined) return;
    setStatus('applying');
    setError(undefined);
    try {
      const applied = await applyEmbeddingRoute(route, current.space);
      // `route` is the one sent: the fields stay open while the daemon applies it.
      onApplied(route);
      setPreview(undefined);
      await queryClient.invalidateQueries({ queryKey: EMBEDDING_SPACE_QUERY_KEY });
      setStatus(applied.restarting ? 'restarting' : 'restartRequired');
    } catch (err) {
      setError(applyError(err));
      setStatus('idle');
    }
  }

  // A rejected apply leaves a preview that no longer holds: dropping it keeps its tick from
  // being re-sent, and a refusal is said in the words the preview uses.
  function applyError(err: unknown): string {
    if (!(err instanceof EmbeddingRouteRejected)) {
      return t('embeddingRoute.applyFailed', { message: messageOf(err) });
    }
    setPreview(undefined);
    if (err.message === 'space_changed') return t('embeddingRoute.spaceChanged');
    const reasons = err.refusals.map((refusal) => refusalText(t, refusal));
    return t('embeddingRoute.applyFailed', { message: reasons.join(' ') || err.message });
  }

  const fields = (defs: readonly SettingDef[], onChange = onValueChange) => (
    <SettingsFields
      variant="plain"
      defs={defs}
      loaded={loaded}
      resetting={undefined}
      onValueChange={onChange}
      pickers={{ AURA_EMBED_MODEL: picker }}
      invalidKeys={manualURLMissing ? new Set(['AURA_EMBED_CLOUD_BASE_URL']) : undefined}
      describedBy={
        manualURLMissing ? { AURA_EMBED_CLOUD_BASE_URL: 'embedding-manual-url-error' } : undefined
      }
    />
  );

  return (
    <div className="flex flex-col py-3">
      <div className="flex flex-col gap-1 px-4">
        <h3 className="text-[0.95rem] font-medium text-text">{t('settings.embedding.heading')}</h3>
        <p className="text-[0.9rem] leading-snug text-text-faint">{t('settings.embedding.body')}</p>
      </div>
      <ChoiceRows
        label={t('settings.embedding.label')}
        value={choice}
        options={(['local', 'openrouter', 'manual'] as const).map((id) => ({
          value: id,
          label: t(`settings.embedding.${id}`),
        }))}
        onChange={choose}
      />
      {choice === 'local' ? fields([localBaseURL]) : null}
      {choice === 'openrouter' ? fields([model]) : null}
      {choice === 'manual' ? (
        <>
          {fields([cloudBaseURL, model], (key, value) => {
            onValueChange(
              key,
              key === 'AURA_EMBED_CLOUD_BASE_URL' ? normalizeEmbeddingCloudBaseURL(value) : value,
            );
          })}
          {keyRow}
        </>
      ) : null}
      {manualURLMissing || modelMissing ? (
        <p
          {...(manualURLMissing ? { id: 'embedding-manual-url-error' } : {})}
          role="alert"
          className="px-4 text-[0.9rem] text-danger"
        >
          {t(
            manualURLMissing
              ? 'settings.embedding.manualURLRequired'
              : 'settings.embedding.modelRequired',
          )}
        </p>
      ) : null}
      {changed && status !== 'restarting' ? (
        <div className="flex flex-col gap-3 px-4 pt-3">
          <p className="text-[0.9rem] leading-snug text-text-faint">
            {t('embeddingRoute.changed')}
          </p>
          <div>
            <Button
              type="button"
              variant="outline"
              className="min-h-[44px]"
              disabled={!valid || (status !== 'idle' && status !== 'restartRequired')}
              aria-busy={status === 'previewing'}
              onClick={() => void runPreview()}
            >
              {status === 'previewing' ? <Spinner /> : <ScanSearch aria-hidden="true" />}
              {t(status === 'previewing' ? 'embeddingRoute.previewing' : 'embeddingRoute.preview')}
            </Button>
          </div>
          {current === undefined ? null : (
            <EmbeddingRoutePreviewCard
              key={routeKey}
              preview={current}
              applying={status === 'applying'}
              onApply={() => void apply()}
            />
          )}
        </div>
      ) : null}
      {error === undefined ? null : (
        <p role="alert" className="px-4 pt-3 text-[0.9rem] text-danger">
          {error}
        </p>
      )}
      {status === 'restarting' || status === 'timedOut' ? (
        <p role="status" className="px-4 pt-3 text-[0.9rem] text-text">
          {t(
            status === 'restarting'
              ? 'embeddingRoute.restarting'
              : 'embeddingRoute.restartTimedOut',
          )}
        </p>
      ) : null}
      {status === 'restartRequired' ? (
        <p role="status" className="px-4 pt-3 text-[0.9rem] text-warning">
          {t('embeddingRoute.restartRequired')}
        </p>
      ) : null}
    </div>
  );
}
