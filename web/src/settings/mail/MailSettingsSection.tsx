import { useTranslation } from 'react-i18next';
import { AnchorRow, SettingsCard } from '../SettingsRows';
import { ProviderAppsPanel } from './providerApps/ProviderAppsPanel';
import { mailAddress } from '@/shell/useMailPage';

// MailSettingsSection is the identity's «Posta e calendario» page in Settings. Accounts are added
// and removed in Posta, so the page links to that page of it. The provider OAuth apps are the
// admin's, and a member's page never asks for them.

const POSTA_ACCOUNTS = mailAddress('/settings/accounts');

interface MailSettingsSectionProps {
  readonly isAdmin: boolean;
}

export function MailSettingsSection({ isAdmin }: MailSettingsSectionProps) {
  const { t } = useTranslation();

  return (
    <>
      <SettingsCard>
        <AnchorRow
          label={t('settings.mail.openPosta')}
          hint={t('settings.mail.accountsNote')}
          to={POSTA_ACCOUNTS}
        />
      </SettingsCard>
      {isAdmin ? <ProviderAppsPanel /> : null}
    </>
  );
}
