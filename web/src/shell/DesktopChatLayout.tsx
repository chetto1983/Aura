import type { ReactNode } from 'react';
import { useDefaultLayout } from 'react-resizable-panels';
import { useTranslation } from 'react-i18next';
import { VoiceModeProvider } from '../chat/voice/VoiceModeProvider';
import { SidePanelResizable } from './ChatSidePanel';
import { ChatWorkspaceControls } from './ChatWorkspaceControls';
import { ConversationSheet } from './ConversationSheet';
import type { SidePanelState } from './useSidePanel';
import { ResizableHandle, ResizablePanel, ResizablePanelGroup } from '@/components/ui/resizable';

const CHAT_SHELL_LAYOUT_ID = 'aura-chat-shell-v3';
const CHAT_WORKSPACE_MIN_WIDTH = '380px';

interface DesktopChatLayoutProps {
  readonly side: SidePanelState;
  readonly conversationId: string;
  readonly navigation: ReactNode;
  readonly workspace: ReactNode;
  /** Undefined where the chat is not shared whole: the main one, which never ends. */
  readonly onShareOpen: (() => void) | undefined;
  readonly onClosePanel: () => void;
  readonly onOpenBoard: () => void;
  readonly onShowList: () => void;
  /** Below the phone breakpoint: the controls row gives way to this sheet. */
  readonly conversationSheet?: { readonly open: boolean; readonly onClose: () => void } | undefined;
}

// Chat's three columns: the resizable conversation rail, the workspace and the right slot.
// `side.panelIds` is dynamic: a tenant's id joins only on a desktop while the slot is mounted, so
// react-resizable-panels v4 namespaces the persisted layout per panel-id set.
export function DesktopChatLayout({
  side,
  conversationId,
  navigation,
  workspace,
  onShareOpen,
  onClosePanel,
  onOpenBoard,
  onShowList,
  conversationSheet,
}: DesktopChatLayoutProps) {
  const { t } = useTranslation();
  const layout = useDefaultLayout({
    id: CHAT_SHELL_LAYOUT_ID,
    panelIds: [...side.panelIds],
    onlySaveAfterUserInteractions: true,
  });
  return (
    <ResizablePanelGroup
      {...layout}
      id={CHAT_SHELL_LAYOUT_ID}
      orientation="horizontal"
      resizeTargetMinimumSize={{ coarse: 32, fine: 12 }}
      className="shell-main-resizable min-w-0"
    >
      <ResizablePanel
        id="chat-navigation"
        defaultSize="15rem"
        minSize="13rem"
        maxSize="28rem"
        groupResizeBehavior="preserve-pixel-size"
        className="h-full min-h-0"
      >
        <aside
          aria-label={t('shell.navigation')}
          className="shell-side-nav flex h-full min-h-0 flex-col border-r border-border bg-surface"
        >
          {navigation}
        </aside>
      </ResizablePanel>
      <ResizableHandle
        id="chat-navigation-resizer"
        aria-label={t('shell.resizeNavigation')}
        className="shell-nav-resize-handle"
        withHandle
      />
      <ResizablePanel
        id="chat-workspace"
        minSize={CHAT_WORKSPACE_MIN_WIDTH}
        className="h-full min-h-0"
        style={{ overflow: 'hidden' }}
      >
        <VoiceModeProvider>
          <div
            className={`grid h-full min-h-0 ${conversationSheet ? 'grid-rows-[minmax(0,1fr)]' : 'grid-rows-[auto_minmax(0,1fr)]'}`}
          >
            {conversationSheet ? null : (
              <ChatWorkspaceControls
                artifactsActive={side.listShown}
                onArtifactsToggle={side.toggleList}
                activityActive={side.activityShown}
                onActivityToggle={side.toggleActivity}
                onShareOpen={onShareOpen}
              />
            )}
            {workspace}
          </div>
          {conversationSheet ? (
            <ConversationSheet
              {...conversationSheet}
              onShareOpen={onShareOpen}
              onShowList={onShowList}
            />
          ) : null}
        </VoiceModeProvider>
      </ResizablePanel>
      {side.panelMounted && side.tenant !== null ? (
        <SidePanelResizable
          tenant={side.tenant}
          conversationId={conversationId}
          onClose={onClosePanel}
          onOpenBoard={onOpenBoard}
          onShowList={onShowList}
        />
      ) : null}
    </ResizablePanelGroup>
  );
}
