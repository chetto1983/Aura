import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useLocation } from 'react-router';
import { usePendingDecisions } from '../activity/usePendingDecisions';
import { AwayChatActivity } from '../chat/presence/AwayChatActivity';
import { activeWorkers, useWatchWorker } from '../chat/workers/workerWatchControls';
import { displayTitle, useAnyUnread, useConversation } from '../conversations/useConversations';
import { useUpdateCenter } from '../update/updateCenterContext';
import { useAreaBar } from './area/areaShell';
import { MoreSheet } from './MoreSheet';
import { PhoneBar } from './PhoneBar';
import type { SurfaceIntent } from './modes';
import { isOpenDocument } from './useRoutedSurface';
import type { ShellSheet } from './useShellSheet';

interface PhoneShellBarProps {
  readonly surface: SurfaceIntent;
  readonly conversationId: string;
  /** The main chat is open and the list has not named it yet. */
  readonly awaitingMain: boolean;
  readonly modes: readonly SurfaceIntent[];
  readonly sheet: ShellSheet;
  readonly onSheet: (sheet: ShellSheet) => void;
  readonly onSelect: (mode: SurfaceIntent) => void;
  readonly onMenu: () => void;
  readonly onAura: () => void;
  /** Aura's panel is open: its presence speaks, the bar's stays quiet. */
  readonly panelOpen: boolean;
  readonly logoutPending: boolean;
  readonly onLogout: () => void;
}

// The phone's bar with what it reads, under the providers AppShell mounts.
export function PhoneShellBar({
  surface,
  conversationId,
  awaitingMain,
  modes,
  sheet,
  onSheet,
  onSelect,
  onMenu,
  onAura,
  panelOpen,
  logoutPending,
  onLogout,
}: PhoneShellBarProps) {
  const { t } = useTranslation();
  const chat = surface === 'chat';
  const reading = isOpenDocument(useLocation().pathname) && surface === 'documents';
  // A page with addresses of its own drops the open conversation; its run goes on.
  const [lastId, setLastId] = useState(conversationId);
  if (conversationId !== '' && conversationId !== lastId) setLastId(conversationId);
  const { data: conversation } = useConversation(chat ? conversationId : '');
  const { workers, statuses } = useWatchWorker();
  const update = useUpdateCenter();
  const { count } = usePendingDecisions();
  const unread = useAnyUnread(chat ? conversationId : '');
  const page = useAreaBar(surface);
  const title = !chat
    ? page.title
    : awaitingMain
      ? 'Aura'
      : conversationId === ''
        ? t('conversations.new')
        : conversation === undefined
          ? t('shell.modes.chat')
          : displayTitle(conversation, t('conversations.untitled'));

  return (
    <>
      {reading ? null : (
        <PhoneBar
          title={title}
          onMenu={onMenu}
          onBack={page.onBack}
          updateWaiting={update?.indicatorVisible === true}
          unread={unread}
          pendingCount={count}
          onAura={onAura}
          panelOpen={panelOpen}
          onTitle={
            chat
              ? () => {
                  onSheet('conversation');
                }
              : undefined
          }
          titleBusy={chat && activeWorkers(workers, statuses).length > 0}
        />
      )}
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
      {chat ? null : <AwayChatActivity conversationId={conversationId || lastId} />}
    </>
  );
}
