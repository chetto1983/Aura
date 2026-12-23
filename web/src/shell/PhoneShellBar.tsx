import { useTranslation } from 'react-i18next';
import { usePendingDecisions } from '../activity/usePendingDecisions';
import { AwayChatActivity } from '../chat/presence/AwayChatActivity';
import { activeWorkers, useWatchWorker } from '../chat/workers/workerWatchControls';
import { displayTitle, useConversation } from '../conversations/useConversations';
import { useUpdateCenter } from '../update/updateCenterContext';
import { MoreSheet } from './MoreSheet';
import { PhoneBar } from './PhoneBar';
import type { SurfaceIntent } from './modes';
import type { ShellSheet } from './useShellSheet';

interface PhoneShellBarProps {
  readonly surface: SurfaceIntent;
  readonly conversationId: string;
  readonly modes: readonly SurfaceIntent[];
  readonly sheet: ShellSheet;
  readonly onSheet: (sheet: ShellSheet) => void;
  readonly onSelect: (mode: SurfaceIntent) => void;
  readonly onMenu: () => void;
  readonly onAura: () => void;
  readonly logoutPending: boolean;
  readonly onLogout: () => void;
}

// The phone's bar with what it reads, under the providers AppShell mounts.
export function PhoneShellBar({
  surface,
  conversationId,
  modes,
  sheet,
  onSheet,
  onSelect,
  onMenu,
  onAura,
  logoutPending,
  onLogout,
}: PhoneShellBarProps) {
  const { t } = useTranslation();
  const chat = surface === 'chat';
  const { data: conversation } = useConversation(chat ? conversationId : '');
  const { workers, statuses } = useWatchWorker();
  const update = useUpdateCenter();
  const { count } = usePendingDecisions();
  const title = !chat
    ? t(`shell.modes.${surface}`)
    : conversationId === ''
      ? t('conversations.new')
      : conversation === undefined
        ? t('shell.modes.chat')
        : displayTitle(conversation, t('conversations.untitled'));

  return (
    <>
      <PhoneBar
        title={title}
        onMenu={onMenu}
        updateWaiting={update?.indicatorVisible === true}
        pendingCount={count}
        onAura={onAura}
        onTitle={
          chat
            ? () => {
                onSheet('conversation');
              }
            : undefined
        }
        titleBusy={chat && activeWorkers(workers, statuses).length > 0}
      />
      <MoreSheet
        open={sheet === 'more'}
        onClose={() => {
          onSheet(null);
        }}
        active={surface}
        modes={modes}
        onSelect={onSelect}
        logoutPending={logoutPending}
        onLogout={onLogout}
      />
      {chat ? null : <AwayChatActivity conversationId={conversationId} />}
    </>
  );
}
