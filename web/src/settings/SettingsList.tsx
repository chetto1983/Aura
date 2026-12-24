import { useTranslation } from 'react-i18next';
import { AreaList } from '../shell/area/AreaList';
import { SETTINGS_AREA, type SettingsPageId } from './settingsSections';
import { PAGE_STATES } from './settingsStates';
import { useSettingsPages } from './useSettingsPage';

interface SettingsListProps {
  /** The row of the page beside the list; none on a phone. */
  readonly current: SettingsPageId | undefined;
  readonly onOpen: (page: SettingsPageId) => void;
}

/** The settings' list, with what each page says on its row. */
export function SettingsList({ current, onOpen }: SettingsListProps) {
  const { t } = useTranslation();
  const visible = useSettingsPages(true);
  return (
    <AreaList
      area={SETTINGS_AREA}
      visible={visible}
      current={current}
      onOpen={onOpen}
      label={t('shell.modes.settings')}
      groupLabel={(group) => t(`settings.groups.${group}`)}
      value={(page) => {
        const State = PAGE_STATES[page];
        return State === undefined ? undefined : <State />;
      }}
    />
  );
}
