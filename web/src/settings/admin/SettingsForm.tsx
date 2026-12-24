import { useState, type ReactNode } from 'react';
import { RefreshCw, Save } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { heldSaveKey, type ModelSettingsState } from '../modelSettingsState';
import { useUnsavedGuard } from '../../shell/area/useUnsavedGuard';
import { Spinner } from '@/components/Spinner';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';

interface SettingsFormProps {
  readonly settings: ModelSettingsState;
  /** Nothing can be saved as the form stands. */
  readonly blocked?: boolean;
  /** Something on the form is not saved by "Salva": it has its own button. */
  readonly pending?: boolean;
  /** Saves every row but the route, which stays on the form. */
  readonly holdRoute?: boolean;
  /** Called once a save has answered, whatever it answered. */
  readonly afterSave?: () => void;
  readonly children: ReactNode;
}

/** A settings page that is one form: its rows, "Salva", what the save answered, and the question
 * before what is typed is left behind. */
export function SettingsForm({
  settings,
  blocked = false,
  holdRoute = false,
  pending = false,
  afterSave,
  children,
}: SettingsFormProps) {
  const { t } = useTranslation();
  const { loaded, loadStatus, saving, resetting, saved, saveError, resetError, dirtyKeys } =
    settings;
  const [sent, setSent] = useState<Readonly<Record<string, string>>>({});
  const dirty = dirtyKeys.length > 0;
  const guard = useUnsavedGuard(dirty || pending, {
    isPending: saving,
    isError: saveError !== undefined,
    unsent: saving && dirtyKeys.some((key) => loaded?.values[key] !== sent[key]),
  });

  if (loaded === undefined) {
    return loadStatus === 'error' ? (
      <Alert variant="destructive">
        <AlertDescription>
          <span>{t('settings.form.loadError')}</span>
          <Button
            type="button"
            variant="outline"
            onClick={() => void settings.reload()}
            className="mt-3"
          >
            <RefreshCw aria-hidden="true" />
            {t('settings.actions.retry')}
          </Button>
        </AlertDescription>
      </Alert>
    ) : (
      <div role="status" className="flex items-center gap-3 px-3 py-6 text-sm text-text-muted">
        <Spinner />
        {t('settings.form.loading')}
      </div>
    );
  }

  const held = saved === undefined ? undefined : heldSaveKey(saved);
  // A held route is still unsaved, and what was said of the save is about that.
  const said = saved !== undefined && (held !== undefined || !dirty);
  const failure =
    saveError !== undefined
      ? t('settings.form.saveError', { message: saveError })
      : resetError !== undefined
        ? t(resetError.restored ? 'settings.form.rereadError' : 'settings.form.resetError', {
            message: resetError.message,
          })
        : undefined;

  return (
    <>
      {children}
      <div className="flex flex-wrap items-center gap-3">
        <Button
          type="button"
          disabled={saving || resetting !== undefined || blocked || !dirty}
          aria-busy={saving}
          onClick={() => {
            setSent(loaded.values);
            void settings.save(undefined, holdRoute).then(afterSave);
          }}
        >
          {saving ? <Spinner /> : <Save aria-hidden="true" />}
          {t('settings.form.save')}
        </Button>
        {said ? (
          <span role="status" className="text-[0.9rem] text-text-muted">
            {t(
              held ?? (pending ? 'settings.servicesPage.savedRoutePending' : 'settings.form.saved'),
            )}
          </span>
        ) : null}
      </div>
      {failure === undefined ? null : (
        <Alert variant="destructive">
          <AlertDescription>{failure}</AlertDescription>
        </Alert>
      )}
      {guard}
    </>
  );
}
