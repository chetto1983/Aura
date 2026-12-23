import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../admin/useAdmin';
import { useAuthulaProvider } from './securityApi';
import { LinkRow } from './SettingsRows';
import {
  SETTINGS_GROUPS,
  settingsRowId,
  visiblePages,
  type SettingsGroupId,
  type SettingsPageDef,
  type SettingsPageId,
} from './settingsSections';
import { PAGE_STATES } from './settingsStates';

interface SettingsListProps {
  /** The row of the page beside the list; none on a phone. */
  readonly current: SettingsPageId | undefined;
  readonly onOpen: (page: SettingsPageId) => void;
}

/** Every page of the settings as a row: cards on a phone, a column beside the page from 48rem. */
export function SettingsList({ current, onOpen }: SettingsListProps) {
  const { t } = useTranslation();
  const { isAdmin } = useCapabilities();
  const pages = visiblePages(isAdmin, useAuthulaProvider(true));
  return (
    <nav aria-label={t('shell.modes.settings')} className="flex flex-col gap-6 px-4 pt-3 pb-12">
      {SETTINGS_GROUPS.map((group) => (
        <Group
          key={group}
          group={group}
          pages={pages.filter((page) => page.group === group)}
          current={current}
          onOpen={onOpen}
        />
      ))}
    </nav>
  );
}

function Group({
  group,
  pages,
  current,
  onOpen,
}: SettingsListProps & {
  readonly group: SettingsGroupId;
  readonly pages: readonly SettingsPageDef[];
}) {
  const { t } = useTranslation();
  const titleId = useId();
  if (pages.length === 0) return null;
  return (
    <div className="flex flex-col gap-2">
      <h2 id={titleId} className="px-3 text-[0.9rem] font-medium text-text-faint">
        {t(`settings.groups.${group}`)}
      </h2>
      <ul
        aria-labelledby={titleId}
        className="max-md:divide-y max-md:divide-border max-md:overflow-hidden max-md:rounded-lg max-md:border max-md:border-border max-md:bg-surface"
      >
        {pages.map((page) => {
          const State = PAGE_STATES[page.id];
          return (
            <li key={page.id}>
              <LinkRow
                id={settingsRowId(page.id)}
                icon={page.icon}
                label={t(page.labelKey)}
                value={State === undefined ? undefined : <State />}
                current={page.id === current}
                onOpen={() => {
                  onOpen(page.id);
                }}
              />
            </li>
          );
        })}
      </ul>
    </div>
  );
}
