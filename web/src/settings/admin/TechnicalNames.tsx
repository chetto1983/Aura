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

// The provider moves only with its address and model, and the search and mail services are chosen
// as a whole: none of these can be put back to its default alone.
const NO_RESET: ReadonlySet<SettingsKey> = new Set(
  [...ROUTING_SETTINGS, ...SERVICES_SCOPE].map((def) => def.key),
);

/** The names behind a page's plain words: for each of its rows the variable, where the value comes
 * from and when a change applies, with the way back to the default. */
export function TechnicalNames({
  defs,
  settings,
}: {
  readonly defs: readonly SettingDef[];
  readonly settings: ModelSettingsState;
}) {
  const { t } = useTranslation();
  const { loaded, saving, resetting } = settings;
  if (loaded === undefined) return null;
  return defs.map((def) => {
    const item = settingRow(loaded, def);
    const label = t(def.plainLabelKey ?? def.labelKey);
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
        {item.overridden && !NO_RESET.has(def.key) ? (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-label={t('settings.names.reset', { label })}
            disabled={saving || resetting !== undefined}
            onClick={() => void settings.resetSetting(def.key)}
          >
            {resetting === def.key ? <Spinner /> : <RotateCcw aria-hidden="true" />}
            {t('settings.actions.reset')}
          </Button>
        ) : null}
      </ActionRow>
    );
  });
}
