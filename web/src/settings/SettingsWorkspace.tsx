import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../admin/useAdmin';
import { AreaWorkspace } from '../shell/area/AreaWorkspace';
import { ModelsPage } from './admin/ModelsPage';
import { ModulesPage } from './admin/ModulesPage';
import { ServicesPage } from './admin/ServicesPage';
import { SpendingPage } from './admin/SpendingPage';
import { AppearancePage } from './AppearancePage';
import { IdentityAccessPanel } from './IdentityAccessPanel';
import { ChatGPTPlanConnection } from './ChatGPTPlanConnection';
import { ProfilePanel } from './ProfilePanel';
import { SecurityPanel } from './SecurityPanel';
import { SettingsList } from './SettingsList';
import { CardBlock, SettingsCard } from './SettingsRows';
import { SharedLinksSection } from './SharedLinksSection';
import { StandingApprovalsPanel } from './StandingApprovalsPanel';
import { TelegramLinkedAccounts } from './TelegramLinkedAccounts';
import { TelegramSettingsPanel } from './TelegramSettingsPanel';
import { TELEGRAM_ACCOUNTS_KEY } from './settingsApi';
import { MailAlertsPage } from './mail/MailAlertsPage';
import { MailSettingsSection } from './mail/MailSettingsSection';
import { NotificationsPage } from './notifications/NotificationsPage';
import { RemindersPage } from './notifications/RemindersPage';
import { RemoteAccessPanel } from './remoteAccess/RemoteAccessPanel';
import { SETTINGS_AREA, type SettingsPageId } from './settingsSections';
import { useSettingsPages } from './useSettingsPage';

interface SettingsWorkspaceProps {
  readonly onCreateIdentity: () => void;
}

/** Administration pages already in rows; the others keep the width of their panels. */
const DRAWN_IN_ROWS: ReadonlySet<SettingsPageId> = new Set([
  'model',
  'budget',
  'backends',
  'modules',
]);

/** Pages that still mount a panel headed with the page's own name: their title is for a screen
 * reader and the focus, until the panel is redrawn without its heading. */
const HEADED_BY_THEIR_PANEL: ReadonlySet<SettingsPageId> = new Set(['channels', 'remote-access']);

// SettingsWorkspace is every identity's settings (docs/superpowers/specs/2026-12-23-settings-
// redesign-design.md): a list, and one page per topic. A desktop opens on Notifications.
export default function SettingsWorkspace({ onCreateIdentity }: SettingsWorkspaceProps) {
  const visible = useSettingsPages(true);
  return (
    <AreaWorkspace
      area={SETTINGS_AREA}
      visible={visible}
      wide={(page) => page.adminOnly && !DRAWN_IN_ROWS.has(page.id)}
      headed={(page) => HEADED_BY_THEIR_PANEL.has(page.id)}
      list={(current, onOpen) => <SettingsList current={current} onOpen={onOpen} />}
      render={(page, _item, { open, back }) => (
        <SettingsPageBody
          page={page}
          onCreateIdentity={onCreateIdentity}
          onOpen={open}
          onBack={back}
        />
      )}
    />
  );
}

function SettingsPageBody({
  page,
  onCreateIdentity,
  onOpen,
  onBack,
}: {
  readonly page: SettingsPageId;
  readonly onCreateIdentity: () => void;
  readonly onOpen: (page: SettingsPageId) => void;
  readonly onBack: () => void;
}) {
  const client = useQueryClient();
  const { isAdmin } = useCapabilities();
  switch (page) {
    case 'notifications':
      return <NotificationsPage isAdmin={isAdmin} onOpen={onOpen} />;
    case 'appearance':
      return <AppearancePage />;
    case 'mail-alerts':
      return <MailAlertsPage onOpenNotifications={onBack} />;
    case 'reminders':
      return <RemindersPage />;
    case 'profile':
      // One place in the tree for both, so that nothing typed is lost if the answer on who
      // they are changes.
      return (
        <>
          <ProfilePanel />
          {isAdmin ? null : <MemberChatGPT />}
        </>
      );
    case 'mail':
      return (
        <MailSettingsSection
          isAdmin={isAdmin}
          onOpenAlerts={() => {
            onOpen('mail-alerts');
          }}
        />
      );
    case 'permissions':
      return <StandingApprovalsPanel />;
    case 'sharing':
      return <SharedLinksSection />;
    case 'security':
      return <SecurityPanel />;
    case 'model':
      return <ModelsPage />;
    case 'budget':
      return <SpendingPage />;
    case 'identities':
      return <IdentityAccessPanel onCreateIdentity={onCreateIdentity} />;
    case 'channels':
      return (
        <>
          <TelegramSettingsPanel
            onLinked={() => void client.invalidateQueries({ queryKey: TELEGRAM_ACCOUNTS_KEY })}
          />
          <TelegramLinkedAccounts />
        </>
      );
    case 'remote-access':
      return <RemoteAccessPanel />;
    case 'backends':
      return <ServicesPage />;
    case 'modules':
      return <ModulesPage />;
  }
}

// A member's ChatGPT account sits on their profile: an administrator connects it with the models,
// a page a member does not have.
function MemberChatGPT() {
  const { t } = useTranslation();
  return (
    <SettingsCard title={t('settings.chatgpt.accountHeading')}>
      <CardBlock>
        <p className="text-[0.9rem] text-text-faint">{t('settings.chatgpt.accountBody')}</p>
        <ChatGPTPlanConnection />
      </CardBlock>
    </SettingsCard>
  );
}
