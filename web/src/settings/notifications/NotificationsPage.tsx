import { useTranslation } from 'react-i18next';
import { ImportantMailRows } from '../mail/MailAlertsPage';
import { routeLabelKey } from '../profileApi';
import { LinkRow, SettingsCard, ValueRow } from '../SettingsRows';
import { settingsRowId, type SettingsPageId } from '../settingsSections';
import { useProfile } from '../useProfile';
import { DeviceList } from './DeviceList';
import { DeviceNotificationsSection } from './DeviceNotificationsSection';
import { QuietHoursSection } from './QuietHoursSection';

interface NotificationsPageProps {
  readonly isAdmin: boolean;
  readonly onOpen: (page: SettingsPageId) => void;
}

/** Everything about being told: on which devices, of what, and when. */
export function NotificationsPage({ isAdmin, onOpen }: NotificationsPageProps) {
  const { t } = useTranslation();
  const route = useProfile().data?.defaultNotify;
  return (
    <>
      <DeviceNotificationsSection
        onOpenRemoteAccess={
          isAdmin
            ? () => {
                onOpen('remote-access');
              }
            : null
        }
      />
      <DeviceList />
      <SettingsCard title={t('settings.notifications.what')}>
        <ValueRow
          label={t('settings.notifications.waits')}
          value={t('settings.notifications.always')}
        />
        <ImportantMailRows
          onOpen={() => {
            onOpen('mail-alerts');
          }}
        />
        <LinkRow
          id={settingsRowId('reminders')}
          label={t('settings.pages.reminders')}
          value={route === undefined ? undefined : t(routeLabelKey(route))}
          onOpen={() => {
            onOpen('reminders');
          }}
        />
      </SettingsCard>
      <QuietHoursSection />
    </>
  );
}
