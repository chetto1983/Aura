import { useId } from 'react';
import { Inbox, Mail } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { MailAlertSection } from './MailAlertSection';
import { ProviderAppsPanel } from './providerApps/ProviderAppsPanel';
import { Button } from '@/components/ui/button';

// MailSettingsSection is the identity's «Posta e calendario» pane in Settings. Accounts are added
// and removed in Posta, which serves its own pages outside the SPA router, so the pane links there
// with a plain anchor. The important-mail alerts are the identity's own; the provider OAuth apps are
// the admin's, and a member's pane never asks for them.

const POSTA_ACCOUNTS_HREF = '/MailClient/settings/accounts';

export function MailSettingsSection({ isAdmin }: { readonly isAdmin: boolean }) {
  const { t } = useTranslation();
  const headingId = useId();

  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-4">
      <h2 id={headingId} className="flex items-center gap-2 text-[20px] font-semibold text-text">
        <Mail aria-hidden="true" className="size-5 text-accent-text" />
        {t('settings.mail.heading')}
      </h2>

      <div className="flex flex-col gap-2">
        <p className="text-[15.5px] text-text-muted">{t('settings.mail.accountsNote')}</p>
        <Button asChild variant="outline" className="self-start whitespace-normal">
          <a href={POSTA_ACCOUNTS_HREF}>
            <Inbox data-icon aria-hidden="true" />
            {t('settings.mail.openPosta')}
          </a>
        </Button>
      </div>

      <MailAlertSection />

      {isAdmin ? <ProviderAppsPanel /> : null}
    </section>
  );
}
