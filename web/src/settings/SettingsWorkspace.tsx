import { useLayoutEffect, useRef } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../admin/useAdmin';
import { usePhoneShell } from '../shell/breakpoints';
import { ModelsPage } from './admin/ModelsPage';
import { SpendingPage } from './admin/SpendingPage';
import { AppearancePage } from './AppearancePage';
import { IdentityAccessPanel } from './IdentityAccessPanel';
import { ModelSettingsPanel } from './ModelSettingsPanel';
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
import { SPEECH_KEYS } from './modelSettingsDefs';
import { MailAlertsPage } from './mail/MailAlertsPage';
import { MailSettingsSection } from './mail/MailSettingsSection';
import { NotificationsPage } from './notifications/NotificationsPage';
import { RemindersPage } from './notifications/RemindersPage';
import { RemoteAccessPanel } from './remoteAccess/RemoteAccessPanel';
import { parentOf, settingsPage, settingsRowId, type SettingsPageId } from './settingsSections';
import { useSettingsPage } from './useSettingsPage';
import { cn } from '@/lib/utils';

interface SettingsWorkspaceProps {
  readonly onCreateIdentity: () => void;
}

/** Administration pages already in rows; the others keep the width of their panels. */
const DRAWN_IN_ROWS: ReadonlySet<SettingsPageId> = new Set(['model', 'budget']);

/** Pages that still mount a panel headed with the page's own name: their title is for a screen
 * reader and the focus, until the panel is redrawn without its heading. */
const HEADED_BY_THEIR_PANEL: ReadonlySet<SettingsPageId> = new Set(['channels', 'remote-access']);

// SettingsWorkspace is every identity's settings (docs/superpowers/specs/2026-12-23-settings-
// redesign-design.md): a list, and one page per topic. A phone shows one or the other, a desktop
// both, and opens on Notifications. Only the open page mounts, so nothing is asked for the others.
export default function SettingsWorkspace({ onCreateIdentity }: SettingsWorkspaceProps) {
  const { t } = useTranslation();
  const phone = usePhoneShell();
  const { page, open, back } = useSettingsPage();
  const shown = settingsPage(page ?? (phone ? undefined : 'notifications'));
  const listRef = useRef<HTMLDivElement>(null);
  const listTop = useRef(0);
  const pageRef = useRef<HTMLElement>(null);
  const titleRef = useRef<HTMLHeadingElement>(null);

  // The focus follows the person: into the page they open, and back to its row. On a phone the
  // title is the shell's bar's, so the page takes the focus, named with it. The first page shown
  // takes none, as nobody opened it from here.
  const before = useRef(page);
  useLayoutEffect(() => {
    const left = before.current;
    before.current = page;
    if (left === page) return;
    if (phone && page === undefined && listRef.current !== null) {
      listRef.current.scrollTop = listTop.current;
    }
    const row =
      left !== undefined && parentOf(left) === page
        ? document.querySelector<HTMLElement>(`#${settingsRowId(left)}:enabled`)
        : null;
    // The list is where it was left, while a page starts from its top: there the row may be below.
    (row ?? titleRef.current ?? pageRef.current)?.focus({
      preventScroll: row === null || page === undefined,
    });
  }, [page, phone]);

  function openPage(next: SettingsPageId) {
    if (next === shown?.id) return;
    listTop.current = listRef.current?.scrollTop ?? listTop.current;
    open(next);
  }

  return (
    <div className="flex h-full min-h-0 bg-bg">
      {phone && shown !== undefined ? null : (
        <div
          ref={listRef}
          data-settings-list
          className="min-h-0 w-full overflow-y-auto scrollbar-gutter-stable md:w-72 md:shrink-0 md:border-r md:border-border"
        >
          <SettingsList current={shown?.parent ?? shown?.id} onOpen={openPage} />
        </div>
      )}
      {shown === undefined ? null : (
        // Keyed by the page, so that each one starts from its top.
        <section
          key={shown.id}
          ref={pageRef}
          tabIndex={-1}
          aria-label={t(shown.labelKey)}
          className="min-h-0 min-w-0 flex-1 overflow-y-auto scrollbar-gutter-stable outline-none"
        >
          <div
            className={cn(
              'mx-auto flex w-full flex-col gap-5 px-4 pt-3 pb-12 md:px-8 md:pt-7',
              shown.adminOnly && !DRAWN_IN_ROWS.has(shown.id) ? 'max-w-5xl' : 'max-w-3xl',
            )}
          >
            {phone ? null : (
              <h1
                ref={titleRef}
                tabIndex={-1}
                className={cn(
                  'font-display text-[1.75rem] leading-tight font-semibold text-text outline-none',
                  HEADED_BY_THEIR_PANEL.has(shown.id) && 'sr-only',
                )}
              >
                {t(shown.labelKey)}
              </h1>
            )}
            <SettingsPageBody
              page={shown.id}
              onCreateIdentity={onCreateIdentity}
              onOpen={openPage}
              onBack={back}
            />
          </div>
        </section>
      )}
    </div>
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
      return <ModelSettingsPanel groups={['backends']} omit={SPEECH_KEYS} />;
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
