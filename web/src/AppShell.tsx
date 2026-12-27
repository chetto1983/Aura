import { Suspense, lazy, useCallback, useEffect, useRef, useState } from 'react';
import { Menu } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useSearchParams } from 'react-router';
import { PostaWorkspace } from './mail/PostaWorkspace';
import { DocumentsPending } from './documents/DocumentsPhoneBar';
import { BottomDock } from './shell/BottomDock';
import { usePhoneShell } from './shell/breakpoints';
import { useRuntimeLine } from './shell/useRuntimeLine';
import { ChatNavigation } from './shell/ChatNavigation';
import { PhoneShellBar } from './shell/PhoneShellBar';
import { useShellSheet } from './shell/useShellSheet';
import { NavigationDrawer } from './shell/NavigationDrawer';
import { ShellHeader } from './shell/ShellHeader';
import type { SurfaceIntent } from './shell/modes';
import { MODES, SURFACE_LOADING, visibleModes } from './shell/modes';
import { useEdgeSwipe } from './shell/useEdgeSwipe';
import { isDocumentsAddress, useRoutedSurface } from './shell/useRoutedSurface';
import { useSettingsLink } from './settings/settingsShell';
import { useAreaChoice, useOpenAreaPage } from './shell/area/areaShell';
import { useSurfaceRestore } from './shell/useSurfaceRestore';
import { useCapabilities } from './admin/useAdmin';
import { ShellOnboarding } from './onboarding/ShellOnboarding';
import { useFirstRunGate } from './onboarding/useFirstRunGate';
import { useRunUsageOwner } from './chat/useRunUsageOwner';
import { useCreateConversation } from './conversations/useConversations';
import { SidePanelDrawer } from './shell/ChatSidePanel';
import { DesktopChatLayout } from './shell/DesktopChatLayout';
import { WorkerWatchProvider } from './chat/workers/WorkerWatchProvider';
import { SidePanelContext } from './shell/sidePanelContext';
import { useComposerDraft } from './shell/useComposerDraft';
import { PrepareReminderContext } from './activity/prepareReminderContext';
import { useSidePanel } from './shell/useSidePanel';
import { useLogoutSession } from './shell/useLogoutSession';
import { useMailPage } from './shell/useMailPage';
import { conversationAddress, useOpenConversation } from './shell/useOpenConversation';
import { useClearNotices } from './shell/clearNotices';
import { useInUse } from './shell/useInUse';
import { usePushNotices } from './shell/usePushNotices';
import { useRunSignals } from './shell/useRunSignals';
import { useSharePanel } from './shell/useSharePanel';
import { ShareModal } from './chat/share/ShareModal';
import {
  ComposerDraftKeyContext,
  composerKey,
  giveBackUnsent,
  moveUnsent,
  writeUnsent,
} from './chat/unsentText';
import type { ThreadOpenAt } from './chat/ExternalStoreChat_props';
import { ChatActivityProvider } from './chat/presence/ChatActivityProvider';
import { ModulesEnding } from './shell/ModulesEnding';
import { SystemUpdateLayer } from './update/SystemUpdateLayer';
import { SystemUpdateProvider } from './update/SystemUpdateProvider';
import { Button } from '@/components/ui/button';

const ExternalStoreChat = lazy(() =>
  import('./chat/ExternalStoreChat').then((mod) => ({ default: mod.ExternalStoreChat })),
);

const StudioWorkspace = lazy(() => import('./studio/StudioWorkspace'));

const GraphExplorer = lazy(() => import('./graph/GraphExplorer'));

const GovernanceWorkspace = lazy(() => import('./governance/GovernanceWorkspace'));
const DocumentsSurface = lazy(() => import('./documents/DocumentsSurface'));
const BoardWorkspace = lazy(() => import('./board/BoardWorkspace'));
const CRMWorkspace = lazy(() => import('./crm/CRMWorkspace'));
const SettingsWorkspace = lazy(() => import('./settings/SettingsWorkspace'));

const CHAT_SHELL_PANEL_IDS = ['chat-navigation', 'chat-workspace'];

export function AppShell() {
  const { t } = useTranslation();
  const [searchParams] = useSearchParams();
  // MUSR-01 (D-03): hide the admin-only surfaces (Strumenti) from the nav when the signed-in
  // identity lacks identity.create. The filtering is cosmetic — the routes are gated
  // server-side by RequireCapability — but keeps a non-admin session from ever landing on a
  // control it cannot use. A non-admin asking for an admin-only page, from storage or from the
  // history, is shown the chat. PasswordChangeGate has read the capabilities before this mounts.
  const { isAdmin, contextWindow, identityId, modules } = useCapabilities();
  const liveModes = visibleModes(MODES, isAdmin, modules);
  const {
    usageState,
    sessionBaseline,
    allocateUsageRunId,
    acceptUsage,
    acceptUsageBaseline,
    resetUsage,
  } = useRunUsageOwner();
  const [activeThreadId, setSelectedId] = useOpenConversation(identityId, resetUsage);
  const chatAddress = conversationAddress(activeThreadId);
  const { surface, setSurface: goTo, showAddress } = useRoutedSurface(liveModes, chatAddress);
  const setSurface = useAreaChoice(surface, goTo);
  const openAreaPage = useOpenAreaPage(goTo);
  const showConversationNavigation = surface === 'chat';
  const createConversation = useCreateConversation();
  const [openAt, setOpenAt] = useState<ThreadOpenAt>();
  const searchHitNonce = useRef(0);
  const selectedIdRef = useRef(activeThreadId);
  useEffect(() => {
    selectedIdRef.current = activeThreadId;
  }, [activeThreadId]);
  // §3.1c: the mobile/tablet overlay surfaces (nav drawer + runtime sheet) are driven by
  // the one-heavy-surface intent reducer, NOT two independent booleans. At `lg` the regions
  // are permanent columns, so these only gate the portaled drawers.
  const surfaces = useSurfaceRestore();
  const closeNav = surfaces.closeNav;
  const {
    draftPrompt: composerDraftPrompt,
    requestComposerDraft,
    consumeComposerDraft,
  } = useComposerDraft(closeNav);
  const showChat = useCallback(() => {
    setSurface('chat');
  }, [setSurface]);
  const { logoutPending, logout } = useLogoutSession();
  // The onboarding+provisioning wizard is a full-screen overlay (D-04), opened by an explicit
  // trigger and covering the shell while active — NOT a surface/mode.
  const [onboardingOpen, setOnboardingOpen] = useState(false);
  const clearOnboardingLink = useCallback(() => {
    setSurface(surface, '/', { replace: true });
  }, [setSurface, surface]);
  const firstRun = useFirstRunGate({
    linkRequested: searchParams.get('onboarding') === '1',
    onOpen: closeNav,
    clearLink: clearOnboardingLink,
  });
  useSettingsLink(closeNav);

  // useSidePanel owns the slot after the chat: its one tenant (the Activity panel as the desktop
  // base, the list, a worker, the browser or an artifact), desktop/mobile, the persisted choice,
  // and the dynamic panel IDs.
  const side = useSidePanel(surfaces, CHAT_SHELL_PANEL_IDS, activeThreadId, showChat);
  const { autoOpen, close: closeSidePanel, open: openSide, isDesktop: sideIsDesktop } = side;
  const { closeIfEmpty } = side;
  // CSS hides the navigation drawer from `lg` up, but left open it would still take Back.
  useEffect(() => {
    if (sideIsDesktop) closeNav();
  }, [closeNav, sideIsDesktop]);
  // Handlers get a click event; `close` would read it as its `intent`.
  const closeSide = useCallback(() => {
    closeSidePanel();
  }, [closeSidePanel]);
  const watchWorker = useCallback(
    (childId: string) => {
      openSide({ kind: 'worker', childId });
    },
    [openSide],
  );
  const phone = usePhoneShell();
  const [sheet, setSheet] = useShellSheet(
    surface,
    !phone || surfaces.navOpen || surfaces.overlayOpen,
  );
  // Not persisted: a reload starts closed (useSharePanel.ts).
  const { shareModalState, openShare, closeShare } = useSharePanel();
  const uncover = useCallback(() => {
    closeNav();
    // Either would stay over the new conversation, and Share would publish that one.
    setSheet(null);
    closeShare();
    // A phone's panel covers what was just asked for.
    if (phone) closeIfEmpty();
  }, [closeIfEmpty, closeNav, closeShare, phone, setSheet]);
  const followNotice = useCallback(
    (path: string) => {
      setSurface(isDocumentsAddress(path) ? 'documents' : 'chat', path);
      uncover();
    },
    [setSurface, uncover],
  );
  const followMailNotice = useCallback(() => {
    setSurface('posta');
    uncover();
  }, [setSurface, uncover]);
  usePushNotices(followNotice, followMailNotice);
  useInUse();
  useClearNotices(surface === 'chat' ? activeThreadId : '');
  const mailPage = useMailPage(chatAddress, setSurface, uncover);
  const showList = useCallback(() => {
    openSide({ kind: 'list' });
  }, [openSide]);
  const openScheduledTasks = useCallback(() => {
    // A desktop's panel leaves with the chat; closing it would store it as collapsed by the person.
    if (!sideIsDesktop) closeSidePanel();
    openAreaPage('governance', 'scheduler');
  }, [closeSidePanel, openAreaPage, sideIsDesktop]);

  const { onArtifact: handleArtifact } = useRunSignals(activeThreadId, () => {
    autoOpen({ kind: 'list' });
  });

  function selectThread(id: string) {
    setSelectedId(id);
    setOpenAt(undefined);
    resetUsage();
    surfaces.closeNav();
    setSurface('chat', conversationAddress(id));
  }

  function openSearchHit(id: string, seq: number) {
    selectThread(id);
    searchHitNonce.current += 1;
    setOpenAt({ threadId: id, seq, nonce: searchHitNonce.current });
  }

  const newChatKey = composerKey('', identityId);
  const ensureThread = useCallback(
    async (text: string) => {
      if (activeThreadId.length > 0) return activeThreadId;
      const conv = await createConversation.mutateAsync().catch((err: unknown) => {
        giveBackUnsent(newChatKey, text);
        throw err;
      });
      moveUnsent(newChatKey, conv.ID);
      setSelectedId(conv.ID);
      showAddress(conversationAddress(conv.ID));
      return conv.ID;
    },
    [activeThreadId, createConversation, newChatKey, setSelectedId, showAddress],
  );

  // Operator report: deleting the ACTIVE conversation left the main pane bound
  // to the dead threadId (messages + composer still live; the next send hit
  // thread-not-found). On a confirmed delete of the active row, reset to the
  // pristine new-chat state — cleared selection + route '/' — the exact state a
  // fresh session starts in: EmptyThreadStarters shows and the NEXT send
  // creates a conversation via ensureThread. Deliberately NOT the eager
  // startNewConversation path: after "delete all" it would immediately mint a
  // fresh empty row, resurrecting the list the operator just emptied.
  const handleConversationDeleted = useCallback(
    (id: string) => {
      writeUnsent(id, '');
      if (id !== selectedIdRef.current) return;
      setSelectedId('');
      resetUsage();
      showAddress('/', { replace: true });
    },
    [resetUsage, setSelectedId, showAddress],
  );

  const openCreateIdentity = useCallback(() => {
    setOnboardingOpen(true);
    closeNav();
  }, [closeNav]);

  // Resolves whether a conversation was started, so a caller can put a draft into it. What was typed
  // in the new chat goes along, unless that draft is to stand alone.
  const startNewConversation = useCallback(
    async (keepTyped: boolean): Promise<boolean> => {
      if (createConversation.isPending) return false;
      try {
        const conv = await createConversation.mutateAsync();
        if (keepTyped) moveUnsent(newChatKey, conv.ID);
        setSelectedId(conv.ID);
        resetUsage();
        closeNav();
        setSurface('chat', conversationAddress(conv.ID));
        return true;
      } catch {
        // The mutation keeps the failure state; the current thread remains selected.
        return false;
      }
    },
    [closeNav, createConversation, newChatKey, resetUsage, setSelectedId, setSurface],
  );

  // A board card's "discuss": its own conversation, or a new one with the card in the composer.
  function discussCard(conversationId: string, draft: string) {
    if (conversationId !== '') {
      selectThread(conversationId);
      return;
    }
    void startNewConversation(false).then((started) => {
      if (started) requestComposerDraft(draft);
    });
  }

  // A follow-up's reminder, from the Activity panel: the sentence goes ahead of anything already
  // typed, in the chat the follow-up was asked in or a new one, and the person sends it.
  function prepareReminder(conversationId: string | null, text: string) {
    // Below `lg` the panel is a drawer over the chat.
    if (!sideIsDesktop) closeSidePanel();
    if (conversationId !== null) {
      selectThread(conversationId);
      requestComposerDraft(text, true);
      return;
    }
    void startNewConversation(true).then((started) => {
      if (started) requestComposerDraft(text, true);
    });
  }

  // No swipe opens the navigation from `lg` up: CSS hides it there.
  const edgeSwipe = useEdgeSwipe(sideIsDesktop ? {} : { onLeftEdge: surfaces.openNav });

  const creating = createConversation.isPending;
  const startChat = () => {
    void startNewConversation(true);
  };
  const list = {
    activeId: activeThreadId,
    onSelect: selectThread,
    onOpenHit: openSearchHit,
    onDeleted: handleConversationDeleted,
  };
  const navigation = (
    <div className="flex h-full min-h-0 flex-col gap-2 bg-surface px-3 py-3">
      <ChatNavigation creating={creating} onNew={startChat} {...list} />
    </div>
  );

  // Hidden from `lg` up, as the Drawer it opens is: on a desktop the click opened nothing.
  const mobileNavButton = (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      aria-label={t('shell.openNavigation')}
      onClick={surfaces.openNav}
      className="rounded-full text-text hover:bg-surface-2 lg:hidden"
    >
      <Menu aria-hidden="true" />
    </Button>
  );

  function selectMobileMode(next: SurfaceIntent) {
    setSurface(next);
    surfaces.closeNav();
  }

  // First child of both <main> branches below, so React keeps the one mail frame (and its
  // open draft) when Chat swaps the rest of the main around it.
  const posta = <PostaWorkspace active={surface === 'posta'} page={mailPage} />;

  // From the phone breakpoint to `lg`, Documents draws its own menu row, loading or not.
  const ownRow = surface === 'documents' && !phone;
  const waitingLine = (
    <div
      role="status"
      className={`grid place-items-center text-sm text-text-muted ${ownRow ? 'min-h-0 flex-1' : 'h-full'}`}
    >
      {t(SURFACE_LOADING[surface])}
    </div>
  );
  const loadingLine = ownRow ? (
    <DocumentsPending mobileMenu={mobileNavButton}>{waitingLine}</DocumentsPending>
  ) : (
    waitingLine
  );

  const workspace = (
    <section
      aria-label={t(surface === 'documents' ? 'documents.title' : 'shell.chatRegion')}
      className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-bg"
    >
      <div className="min-h-0 flex-1 overflow-hidden">
        <Suspense fallback={loadingLine}>
          {surface === 'studio' ? (
            <StudioWorkspace />
          ) : surface === 'graph' ? (
            <GraphExplorer />
          ) : surface === 'governance' ? (
            <GovernanceWorkspace />
          ) : surface === 'documents' ? (
            <DocumentsSurface mobileMenu={phone ? undefined : mobileNavButton} />
          ) : surface === 'board' ? (
            <BoardWorkspace onDiscuss={discussCard} />
          ) : surface === 'crm' ? (
            <CRMWorkspace />
          ) : surface === 'settings' ? (
            <SettingsWorkspace onCreateIdentity={openCreateIdentity} />
          ) : (
            <ComposerDraftKeyContext.Provider value={composerKey(activeThreadId, identityId)}>
              <ExternalStoreChat
                threadId={activeThreadId}
                onEnsureThread={ensureThread}
                onUsage={acceptUsage}
                onUsageBaseline={acceptUsageBaseline}
                allocateUsageRunId={allocateUsageRunId}
                onArtifact={handleArtifact}
                draftPrompt={composerDraftPrompt}
                onDraftPromptConsumed={consumeComposerDraft}
                onRequestDraftPrompt={requestComposerDraft}
                openAt={openAt}
              />
            </ComposerDraftKeyContext.Provider>
          )}
        </Suspense>
      </div>
    </section>
  );

  const runtime = useRuntimeLine(surface, phone, {
    usageState,
    sessionBaseline,
    conversationId: activeThreadId,
    windowTokens: contextWindow,
  });
  return (
    <SystemUpdateProvider>
      <SidePanelContext.Provider value={side.slot}>
        <PrepareReminderContext.Provider value={prepareReminder}>
          <WorkerWatchProvider
            conversationId={activeThreadId}
            onWatchWorker={watchWorker}
            onViewReport={showList}
          >
            <ChatActivityProvider>
              {/* `relative` is load-bearing, not cosmetic: it makes the shell the containing
          block for stray position:absolute descendants (sr-only status spans in the
          chat/tool cards) that would otherwise resolve to the ICB at their deep static
          Y in a long chat, escape every overflow-y-auto clip, and extend the document
          height — the "empty band below the footer" over-scroll. With the shell as
          their containing block, its overflow-hidden clips them at 100dvh. */}
              <div
                className="aura-shell relative grid h-[100dvh] min-h-0 overflow-hidden bg-bg text-text [grid-template-rows:auto_minmax(0,1fr)_auto]"
                data-surface={surface}
                {...edgeSwipe}
              >
                <div className="min-w-0">
                  {phone ? (
                    <PhoneShellBar
                      surface={surface}
                      conversationId={activeThreadId}
                      modes={liveModes}
                      sheet={sheet}
                      onSheet={setSheet}
                      onSelect={setSurface}
                      onMenu={surfaces.openNav}
                      onAura={() => {
                        openSide({ kind: 'activity' });
                      }}
                      panelOpen={side.activityShown}
                      logoutPending={logoutPending}
                      onLogout={() => {
                        void logout();
                      }}
                    />
                  ) : (
                    <ShellHeader
                      activeMode={surface}
                      modes={liveModes}
                      onModeSelect={(next) => {
                        setSurface(next);
                        if (next !== 'chat') surfaces.closeNav();
                      }}
                      onNavigationOpen={surfaces.openNav}
                      navigationAvailable
                      logoutPending={logoutPending}
                      onLogout={() => {
                        void logout();
                      }}
                    />
                  )}
                  {surface === 'settings' ? null : <ModulesEnding />}
                </div>

                {/* Chat keeps the resizable conversation rail while the workspace gets the
          remaining row width; runtime readiness is summarized in the header. */}
                {showConversationNavigation ? (
                  <main className="shell-main grid min-h-0 grid-cols-1">
                    {posta}
                    <DesktopChatLayout
                      side={side}
                      conversationId={activeThreadId}
                      navigation={navigation}
                      workspace={workspace}
                      onShareOpen={openShare}
                      onClosePanel={closeSide}
                      onOpenBoard={openScheduledTasks}
                      onShowList={showList}
                      conversationSheet={
                        phone
                          ? {
                              open: sheet === 'conversation',
                              onClose: () => {
                                setSheet(null);
                              },
                            }
                          : undefined
                      }
                    />
                  </main>
                ) : (
                  <main className="shell-main grid min-h-0 grid-cols-1 lg:grid-cols-[minmax(0,1fr)]">
                    {posta}
                    {surface === 'posta' ? null : workspace}
                  </main>
                )}

                <BottomDock>{runtime.dock}</BottomDock>
                {runtime.mounted}

                <NavigationDrawer
                  open={surfaces.navOpen}
                  onClose={surfaces.closeNav}
                  phone={phone}
                  surface={surface}
                  modes={liveModes}
                  onSelect={selectMobileMode}
                  onMore={() => {
                    surfaces.closeNav();
                    setSheet('more');
                  }}
                  creating={creating}
                  onNew={startChat}
                  list={list}
                />

                {/* D-04: below `lg` the slot is a Drawer: one heavy overlay at a time with the nav's. */}
                <SidePanelDrawer
                  open={!side.isDesktop && side.active}
                  tenant={side.tenant}
                  conversationId={activeThreadId}
                  onClose={closeSidePanel}
                  onOpenBoard={openScheduledTasks}
                  onShowList={showList}
                  phone={runtime.phone}
                />

                <ShellOnboarding
                  wizardOpen={onboardingOpen}
                  onWizardClose={() => {
                    setOnboardingOpen(false);
                  }}
                  firstRun={firstRun}
                />
                {/* 37F plan 15: the conditional-mount idiom of the onboarding overlays — mounted
          only while open, so ShareModal's internal state resets to 'idle' fresh every time
          (D-01: never resumes a stale tier selection or a previous mint's state). */}
                {shareModalState === 'open' ? (
                  <ShareModal threadId={activeThreadId} onClose={closeShare} />
                ) : null}
                <SystemUpdateLayer suppressed={onboardingOpen || firstRun.open} />
              </div>
            </ChatActivityProvider>
          </WorkerWatchProvider>
        </PrepareReminderContext.Provider>
      </SidePanelContext.Provider>
    </SystemUpdateProvider>
  );
}
