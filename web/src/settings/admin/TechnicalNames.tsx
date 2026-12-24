import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { RotateCcw } from 'lucide-react';
import {
  ROUTING_SETTINGS,
  SERVICES_SCOPE,
  type SettingDef,
  type SettingsKey,
} from '../modelSettingsDefs';
import { settingRow, type ModelSettingsState } from '../modelSettingsState';
import { ActionRow } from '../SettingsRows';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

// The provider, its address and its model move together, and the search and mail services are
// chosen as a whole: none of these can be put back to its default alone.
const NO_RESET: ReadonlySet<SettingsKey> = new Set([
  'AURA_LLM_BASE_URL',
  'AURA_LLM_MODEL',
  ...[...ROUTING_SETTINGS, ...SERVICES_SCOPE].map((def) => def.key),
]);

// A key is deleted at once and nobody can read it back: what stops working is asked first.
const KEY_QUESTIONS: Partial<Record<SettingsKey, string>> = {
  ANTHROPIC_API_KEY: 'claude',
  AURA_OPENROUTER_MANAGEMENT_KEY: 'management',
};

/** The names behind a page's plain words: for each of its rows the variable, where the value comes
 * from and when a change applies, with the way back to the default. */
export function TechnicalNames({
  defs,
  settings,
  noReset,
}: {
  readonly defs: readonly SettingDef[];
  readonly settings: ModelSettingsState;
  /** Rows the page cannot restore as it stands. */
  readonly noReset?: ReadonlySet<SettingsKey> | undefined;
}) {
  const { t } = useTranslation();
  const [asking, setAsking] = useState<SettingsKey>();
  const { loaded, saving, resetting } = settings;
  if (loaded === undefined) return null;
  return defs.map((def) => {
    const item = settingRow(loaded, def);
    const label = t(def.plainLabelKey ?? def.labelKey);
    const question = KEY_QUESTIONS[def.key];
    const reset = () => void settings.resetSetting(def.key);
    const button = (
      <Button
        type="button"
        variant="ghost"
        size="sm"
        aria-label={t('settings.names.reset', { label })}
        disabled={saving || resetting !== undefined}
        onClick={question === undefined ? reset : undefined}
      >
        {resetting === def.key ? <Spinner /> : <RotateCcw aria-hidden="true" />}
        {t('settings.actions.reset')}
      </Button>
    );
    return (
      <ActionRow
        key={def.key}
        label={label}
        hint={[
          def.key,
          t(item.overridden ? 'settings.names.here' : 'settings.names.default'),
          t(`settings.applied.${item.applied}`),
        ].join(' · ')}
      >
        {!item.overridden ||
        NO_RESET.has(def.key) ||
        noReset?.has(def.key) === true ? null : question === undefined ? (
          button
        ) : (
          <ConfirmDialog
            trigger={button}
            open={asking === def.key}
            onOpenChange={(open) => {
              setAsking(open ? def.key : undefined);
            }}
            title={t(`settings.deleteKey.${question}.title`)}
            description={t(`settings.deleteKey.${question}.body`)}
            cancelLabel={t('settings.deleteKey.cancel')}
            confirmLabel={t('settings.deleteKey.confirm')}
            onConfirm={() => {
              setAsking(undefined);
              reset();
            }}
          />
        )}
      </ActionRow>
    );
  });
}
