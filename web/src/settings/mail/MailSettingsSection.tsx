import { useTranslation } from 'react-i18next';
import { AnchorRow, LinkRow, SettingsCard } from '../SettingsRows';
import { ProviderAppsPanel } from './providerApps/ProviderAppsPanel';
import { useMailAlert } from './useMailAlert';

// MailSettingsSection is the identity's «Posta e calendario» page in Settings. Accounts are added
// and removed in Posta, which serves its own pages outside the SPA router, so the page links there
// with a plain anchor. The important-mail alerts are set with the notifications, and this leads to
// them; the provider OAuth apps are the admin's, and a member's page never asks for them.

const POSTA_ACCOUNTS_HREF = '/MailClient/settings/accounts';

interface MailSettingsSectionProps {
  readonly isAdmin: boolean;
  readonly onOpenAlerts: () => void;
}

export function MailSettingsSection({ isAdmin, onOpenAlerts }: MailSettingsSectionProps) {
  const { t } = useTranslation();
  const enabled = useMailAlert().status.data?.enabled;

  return (
    <>
      <SettingsCard>
        <AnchorRow
          label={t('settings.mail.openPosta')}
          hint={t('settings.mail.accountsNote')}
          href={POSTA_ACCOUNTS_HREF}
        />
      </SettingsCard>
      <SettingsCard>
        <LinkRow
          label={t('settings.pages.mail-alerts')}
          value={
            enabled === undefined
              ? undefined
              : t(enabled ? 'settings.mail.alert.stateOn' : 'settings.mail.alert.stateOff')
          }
          onOpen={onOpenAlerts}
        />
      </SettingsCard>
      {isAdmin ? <ProviderAppsPanel /> : null}
    </>
  );
}
