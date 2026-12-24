import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import type { SettingDef } from '../modelSettingsDefs';
import { settingRow, type ModelSettingsState, type SaveReport } from '../modelSettingsState';
import { ActionRow } from '../SettingsRows';
import { Button } from '@/components/ui/button';
import { SecretInput } from '@/components/ui/secret-input';

/** A key's row. What is stored is never shown: the row says whether there is one, and "Cambia"
 * opens an empty field for a new one, until the next save. */
export function SecretRow({
  def,
  settings,
}: {
  readonly def: SettingDef;
  readonly settings: ModelSettingsState;
}) {
  const { t } = useTranslation();
  const field = useRef<HTMLInputElement>(null);
  const [opened, setOpened] = useState<{ readonly after: SaveReport | undefined }>();

  useEffect(() => {
    if (opened !== undefined) field.current?.focus();
  }, [opened]);

  const { loaded, saved } = settings;
  // The save that answers closes the field: what was typed in it is stored.
  if (opened !== undefined && saved !== undefined && saved !== opened.after) setOpened(undefined);

  if (loaded === undefined) return null;
  const value = loaded.values[def.key] ?? '';
  const label = t(def.plainLabelKey ?? def.labelKey);
  const helpKey = def.plainHelpKey ?? def.helpKey;
  const open = value !== '' || opened !== undefined;
  const stored = settingRow(loaded, def).has_value;
  const hint = [helpKey, stored ? undefined : def.unsetHelpKey]
    .flatMap((key) => (key === undefined ? [] : [t(key)]))
    .join(' ');

  return (
    <div data-setting={def.key}>
      <ActionRow label={label} {...(hint === '' ? {} : { hint })}>
        <span data-slot="item-value" className="text-text-faint">
          {t(stored ? 'settings.key.saved' : 'settings.key.notSet')}
        </span>
        {open ? null : (
          <Button
            type="button"
            variant="outline"
            size="sm"
            aria-label={t('settings.key.changeLabel', { label })}
            onClick={() => {
              setOpened({ after: saved });
            }}
          >
            {t('settings.key.change')}
          </Button>
        )}
      </ActionRow>
      {open ? (
        <div className="px-4 pb-3">
          <SecretInput
            ref={field}
            aria-label={label}
            value={value}
            placeholder={def.placeholder}
            showLabel={t('secret.show', { label })}
            hideLabel={t('secret.hide', { label })}
            onChange={(event) => {
              settings.setValue(def.key, event.target.value);
            }}
            className="text-base md:text-base"
          />
        </div>
      ) : null}
    </div>
  );
}
