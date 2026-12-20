import { Suspense, lazy, useCallback, useEffect, useRef, useState } from 'react';
import { Menu, SquarePen } from 'lucide-react';
import { useDefaultLayout } from 'react-resizable-panels';
import { useTranslation } from 'react-i18next';
import { useNavigate, useParams, useSearchParams } from 'react-router';
import { RuntimeFooter } from './chat/RuntimeFooter';
import { ConversationSidebar } from './conversations/ConversationSidebar';
import { PostaWorkspace } from './mail/PostaWorkspace';
import { BottomDock } from './shell/BottomDock';
import { Drawer } from './shell/Drawer';
import { MobileAppSidebar } from './shell/MobileAppSidebar';
import { ShellHeader } from './shell/ShellHeader';
import type { SurfaceIntent } from './shell/modes';
import { MODES, SURFACE_LOADING, isAdminMode, visibleModes } from './shell/modes';
import { useEdgeSwipe } from './shell/useEdgeSwipe';
import { useRoutedSurface } from './shell/useRoutedSurface';
import { isSettingsSectionId } from './settings/settingsSections';
import { storeSettingsSection } from './settings/useSettingsSection';
import { useSurfaceRestore } from './shell/useSurfaceRestore';
import { useCapabilities } from './admin/useAdmin';
import { useFirstRunGate } from './onboarding/useFirstRunGate';
import { useRunUsageOwner } from './chat/useRunUsageOwner';
import { useCreateConversation } from './conversations/useConversations';
import { SidePanelDrawer, SidePanelResizable } from './shell/ChatSidePanel';
import { WorkerWatchProvider } from './chat/workers/WorkerWatchProvider';
import { ChatWorkspaceControls } from './shell/ChatWorkspaceControls';
import { SidePanelContext } from './shell/sidePanelContext';
import { useComposerDraft } from './shell/useComposerDraft';
import { useSidePanel } from './shell/useSidePanel';
import { useLogoutSession } from './shell/useLogoutSession';
import { useRunSignals } from './shell/useRunSignals';
import { useSharePanel } from './shell/useSharePanel';
import { ShareModal } from './chat/share/ShareModal';
import type { ThreadOpenAt } from './chat/ExternalStoreChat_props';
import { VoiceModeProvider } from './chat/voice/VoiceModeProvider';
import { ChatActivityProvider } from './chat/presence/ChatActivityProvider';
import { SystemUpdateLayer } from './update/SystemUpdateLayer';
import { SystemUpdateProvider } from './update/SystemUpdateProvider';
import { Button } from '@/components/ui/button';
import { ResizableHandle, ResizablePanel, ResizablePanelGroup } from '@/components/ui/resizable';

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

const OnboardingWizard = lazy(() => import('./onboarding/OnboardingWizard'));
const FirstRunSetup = lazy(() => import('./onboarding/FirstRunSetup'));

const CHAT_SHELL_LAYOUT_ID = 'aura-chat-shell-v3';
const CHAT_SHELL_PANEL_IDS = ['chat-navigation', 'chat-workspace'];
const CHAT_WORKSPACE_MIN_WIDTH = '380px';

export function AppShell() {
  const { t } = useTranslation();
  const { id: routeId } = useParams<{ id: string }>();
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const { surface, setSurface } = useRoutedSurface();
  // MUSR-01 (D-03): hide the admin-only surfaces (Governance) from the nav when the signed-in
  // identity lacks identity.create. The filtering is cosmetic — the routes are gated
  // server-side by RequireCapability — but keeps a non-admin session from ever landing on a
  // control it cannot use. A non-admin whose restored surface is admin-only is bounced back to
  // chat once capabilities resolve (fail-closed while loading).
  const { isAdmin, isLoading: capabilitiesLoading, contextWindow } = useCapabilities();
  const desktopModes = visibleModes(MODES, isAdmin);
  const liveModes = visibleModes(MODES, isAdmin);
  useEffect(() => {
    if (!capabilitiesLoading && !isAdmin && isAdminMode(surface)) {
      setSurface('chat');
    }
  }, [capabilitiesLoading, isAdmin, surface, setSurface]);
  const showConversationNavigation = surface === 'chat';
  const createConversation = useCreateConversation();
  const [selectedId, setSelectedId] = useState(routeId ?? '');
  const [openAt, setOpenAt] = useState<ThreadOpenAt>();
  const searchHitNonce = useRef(0);
  const selectedIdRef = useRef(selectedId);
  useEffect(() => {
    selectedIdRef.current = selectedId;
  }, [selectedId]);
  const [lastRouteId, setLastRouteId] = useState(routeId ?? '');
  const {
    usageState,
    sessionBaseline,
    allocateUsageRunId,
    acceptUsage,
    acceptUsageBaseline,
    resetUsage,
  } = useRunUsageOwner();
  const [approvalsOpen, setApprovalsOpen] = useState(false);
  // §3.1c: the mobile/tablet overlay surfaces (nav drawer + runtime sheet) are driven by
  // the one-heavy-surface intent reducer, NOT two independent booleans. At `lg` the regions
  // are permanent columns, so these only gate the portaled drawers.
  const surfaces = useSurfaceRestore();
  const closeNav = surfaces.closeNav;
  const showChat = useCallback(() => {
    setSurface('chat');
    closeNav();
  }, [closeNav, setSurface]);
  const {
    draftPrompt: composerDraftPrompt,
    requestComposerDraft,
    consumeComposerDraft,
  } = useComposerDraft(showChat);
  const packPinsIntoComposer = useCallback(
    (text: string) => {
      requestComposerDraft(text, true);
    },
    [requestComposerDraft],
  );
  const { logoutPending, logout } = useLogoutSession();
  // The onboarding+provisioning wizard is a full-screen overlay (D-04), opened by an explicit
  // trigger and covering the shell while active — NOT a surface/mode.
  const [onboardingOpen, setOnboardingOpen] = useState(false);
  const clearOnboardingLink = useCallback(() => {
    void navigate('/', { replace: true });
  }, [navigate]);
  const firstRun = useFirstRunGate({
    linkRequested: searchParams.get('onboarding') === '1',
    onOpen: closeNav,
    clearLink: clearOnboardingLink,
  });
  const deepLinkedSettings = useRef(false);

  const nextRouteId = routeId ?? '';
  if (nextRouteId !== lastRouteId) {
    setLastRouteId(nextRouteId);
    if (nextRouteId !== selectedId) {
      setSelectedId(nextRouteId);
      resetUsage();
    }
  }

  const activeThreadId = selectedId;

  // useSidePanel owns the slot after the chat: its one tenant (list, worker, browser or artifact),
  // desktop/mobile, the persisted choice, and the dynamic panel IDs.
  const side = useSidePanel(surfaces, CHAT_SHELL_PANEL_IDS, activeThreadId, packPinsIntoComposer);
  const { autoOpen, close: closeSidePanel, open: openSide } = side;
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
  const showList = useCallback(() => {
    openSide({ kind: 'list' });
  }, [openSide]);
  const openGovernance = useCallback(() => {
    closeSidePanel();
    setSurface('governance');
  }, [closeSidePanel, setSurface]);

  // 37F plan 14: useSharePanel owns the share modal's open/closed state (not persisted, no
  // desktop/mobile split — see useSharePanel.ts). Plan 37F-15 (below) mounts the actual
  // ShareModal via the conditional-mount idiom, gated on shareModalState.
  const { shareModalState, openShare, closeShare } = useSharePanel();

  const { onArtifact: handleArtifact } = useRunSignals(activeThreadId, () => {
    autoOpen({ kind: 'list' });
  });

  // `?settings=<section>` opens the Settings surface on one pane, then cleans the URL — the
  // same one-shot idiom as ?onboarding=1 (useFirstRunGate). Surfaces are not routed in this
  // shell, so the parameter hands the choice to the pane's own persisted selection rather than
  // becoming a route. Settings is every identity's: a member who follows a link to an admin
  // pane lands on the first pane their rail shows (useSettingsSection).
  useEffect(() => {
    const requested = searchParams.get('settings');
    if (!isSettingsSectionId(requested) || deepLinkedSettings.current) return;
    deepLinkedSettings.current = true;
    storeSettingsSection(requested);
    setSurface('settings');
    closeNav();
    void navigate('/', { replace: true });
  }, [closeNav, navigate, searchParams, setSurface]);

  function selectThread(id: string) {
    setSurface('chat');
    setSelectedId(id);
    setOpenAt(undefined);
    resetUsage();
    surfaces.closeNav();
    void navigate(`/c/${encodeURIComponent(id)}`);
  }

  function openSearchHit(id: string, seq: number) {
    selectThread(id);
    searchHitNonce.current += 1;
    setOpenAt({ threadId: id, seq, nonce: searchHitNonce.current });
  }

  const ensureThread = useCallback(async () => {
    if (activeThreadId.length > 0) return activeThreadId;
    const conv = await createConversation.mutateAsync();
    setSelectedId(conv.ID);
    void navigate(`/c/${encodeURIComponent(conv.ID)}`);
    return conv.ID;
  }, [activeThreadId, createConversation, navigate]);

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
      if (id !== selectedIdRef.current) return;
      setSelectedId('');
      resetUsage();
      void navigate('/', { replace: true });
    },
    [resetUsage, navigate],
  );

  const openCreateIdentity = useCallback(() => {
    setOnboardingOpen(true);
    closeNav();
  }, [closeNav]);

  // Resolves whether a conversation was started, so a caller can put a draft into it.
  const startNewConversation = useCallback(async (): Promise<boolean> => {
    if (createConversation.isPending) return false;
    try {
      const conv = await createConversation.mutateAsync();
      setSurface('chat');
      setSelectedId(conv.ID);
      resetUsage();
      closeNav();
      void navigate(`/c/${encodeURIComponent(conv.ID)}`);
      return true;
    } catch {
      // The mutation keeps the failure state; the current thread remains selected.
      return false;
    }
  }, [closeNav, createConversation, navigate, resetUsage, setSurface]);

  // A board card's "discuss": its own conversation, or a new one with the card in the composer.
  function discussCard(conversationId: string, draft: string) {
    if (conversationId !== '') {
      selectThread(conversationId);
      return;
    }
    void startNewConversation().then((started) => {
      if (started) requestComposerDraft(draft);
    });
  }

  const edgeSwipe = useEdgeSwipe({
    onLeftEdge: surfaces.openNav,
    onLeftClose: surfaces.closeNav,
    isLeftOpen: surfaces.navOpen,
  });

  // `panelIds` is dynamic: the artifacts id joins only on desktop when open, so
  // react-resizable-panels v4 namespaces the persisted layout per panel-id set — the 2-panel key
  // stays untouched while the 3-panel arrangement persists under a distinct key (RESEARCH
  // Pattern 1 / D-02, no CHAT_SHELL_LAYOUT_ID bump).
  const chatShellLayout = useDefaultLayout({
    id: CHAT_SHELL_LAYOUT_ID,
    panelIds: [...side.panelIds],
    onlySaveAfterUserInteractions: true,
  });

  const navigation = (
    <div className="flex h-full min-h-0 flex-col gap-2 bg-surface px-3 py-3">
      <Button
        type="button"
        variant="ghost"
        disabled={createConversation.isPending}
        aria-busy={createConversation.isPending}
        onClick={() => {
          void startNewConversation();
        }}
        className="h-11 min-h-11 w-full justify-start rounded-lg bg-surface-2 px-3 text-[14px] font-semibold text-text hover:bg-surface-3"
      >
        <SquarePen data-icon="inline-start" aria-hidden="true" focusable="false" />
        {createConversation.isPending ? t('conversations.newPending') : t('conversations.new')}
      </Button>
      <ConversationSidebar
        activeId={activeThreadId}
        onSelect={selectThread}
        onOpenHit={openSearchHit}
        onDeleted={handleConversationDeleted}
      />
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

  const mobileNavigation = (
    <MobileAppSidebar activeMode={surface} onModeSelect={selectMobileMode} modes={liveModes}>
      <div className="flex h-full min-h-0 flex-col gap-2">
        <Button
          type="button"
          variant="ghost"
          disabled={createConversation.isPending}
          aria-busy={createConversation.isPending}
          onClick={() => {
            void startNewConversation();
          }}
          className="h-11 min-h-11 w-full justify-start rounded-lg bg-surface-2 px-3 text-[14px] font-semibold text-text hover:bg-surface-3"
        >
          <SquarePen aria-hidden="true" focusable="false" />
          {createConversation.isPending ? t('conversations.newPending') : t('conversations.new')}
        </Button>
        <ConversationSidebar
          activeId={activeThreadId}
          onSelect={selectThread}
          onOpenHit={openSearchHit}
          onDeleted={handleConversationDeleted}
        />
      </div>
    </MobileAppSidebar>
  );

  // First child of both <main> branches below, so React keeps the one mail frame (and its
  // open draft) when Chat swaps the rest of the main around it.
  const posta = <PostaWorkspace active={surface === 'posta'} />;

  const workspace = (
    <section
      aria-label={t(surface === 'documents' ? 'documents.title' : 'shell.chatRegion')}
      className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-bg"
    >
      <div className="min-h-0 flex-1 overflow-hidden">
        <Suspense
          fallback={
            <div role="status" className="grid h-full place-items-center text-sm text-text-muted">
              {t(SURFACE_LOADING[surface])}
            </div>
          }
        >
          {surface === 'studio' ? (
            <StudioWorkspace />
          ) : surface === 'graph' ? (
            <GraphExplorer />
          ) : surface === 'governance' ? (
            <GovernanceWorkspace />
          ) : surface === 'documents' ? (
            <DocumentsSurface mobileMenu={mobileNavButton} />
          ) : surface === 'board' ? (
            <BoardWorkspace mobileMenu={mobileNavButton} onDiscuss={discussCard} />
          ) : surface === 'crm' ? (
            <CRMWorkspace mobileMenu={mobileNavButton} />
          ) : surface === 'settings' ? (
            <SettingsWorkspace onCreateIdentity={openCreateIdentity} />
          ) : (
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
          )}
        </Suspense>
      </div>
    </section>
  );

  return (
    <SystemUpdateProvider>
      <SidePanelContext.Provider value={side.slot}>
        <WorkerWatchProvider
          conversationId={activeThreadId}
          onWatchWorker={watchWorker}
          onViewReport={showList}
        >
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
            <ShellHeader
              activeMode={surface}
              approvalsOpen={approvalsOpen}
              modes={desktopModes}
              onModeSelect={(next) => {
                setSurface(next);
                if (next !== 'chat') surfaces.closeNav();
              }}
              onNavigationOpen={surfaces.openNav}
              navigationAvailable
              onApprovalsToggle={() => {
                setApprovalsOpen((v) => !v);
              }}
              onApprovalOpen={(id) => {
                selectThread(id);
                setApprovalsOpen(false);
              }}
              logoutPending={logoutPending}
              onLogout={() => {
                void logout();
              }}
            />

            {/* Chat keeps the resizable conversation rail while the workspace gets the
          remaining row width; runtime readiness is summarized in the header. */}
            {showConversationNavigation ? (
              <main className="shell-main grid min-h-0 grid-cols-1">
                {posta}
                <ResizablePanelGroup
                  {...chatShellLayout}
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
                      <ChatActivityProvider>
                        <div className="grid h-full min-h-0 grid-rows-[auto_minmax(0,1fr)]">
                          <ChatWorkspaceControls
                            artifactsActive={side.active && side.tenant?.kind === 'list'}
                            onArtifactsToggle={side.toggleList}
                            activityActive={side.active && side.tenant?.kind === 'activity'}
                            onActivityToggle={side.toggleActivity}
                            onShareOpen={openShare}
                          />
                          {workspace}
                        </div>
                      </ChatActivityProvider>
                    </VoiceModeProvider>
                  </ResizablePanel>
                  {side.panelMounted && side.tenant !== null ? (
                    <SidePanelResizable
                      tenant={side.tenant}
                      conversationId={activeThreadId}
                      onClose={closeSide}
                      onOpenBoard={openGovernance}
                      onShowList={showList}
                    />
                  ) : null}
                </ResizablePanelGroup>
              </main>
            ) : (
              <main className="shell-main grid min-h-0 grid-cols-1 lg:grid-cols-[minmax(0,1fr)]">
                {posta}
                {surface === 'posta' ? null : workspace}
              </main>
            )}

            <BottomDock activeMode={surface} onModeSelect={setSurface} modes={liveModes}>
              {surface === 'chat' && (
                <RuntimeFooter
                  usageState={usageState}
                  conversationId={activeThreadId}
                  {...(contextWindow !== undefined ? { windowTokens: contextWindow } : {})}
                  {...(sessionBaseline !== undefined ? { sessionBaseline } : {})}
                />
              )}
            </BottomDock>

            <Drawer open={surfaces.navOpen} side="left" title="Aura" onClose={surfaces.closeNav}>
              {mobileNavigation}
            </Drawer>

            {/* D-04: below `lg` the slot collapses into the shared right Drawer, routed through
          useSurfaceRestore's overlay slot so it obeys "one heavy overlay at a time" against the
          nav drawer. Opened by the same toggle; identical portal/trap/Esc UX. */}
            <SidePanelDrawer
              open={!side.isDesktop && side.active}
              tenant={side.tenant}
              conversationId={activeThreadId}
              onClose={closeSide}
              onOpenBoard={openGovernance}
              onShowList={showList}
            />

            {/* Full-screen onboarding wizard overlay (D-04) — a lazy chunk covering the shell when
          active. It is NOT a surface/mode; an explicit trigger opens it and its own close button
          (or completion) dismisses it. */}
            {onboardingOpen ? (
              <Suspense
                fallback={
                  <div
                    role="status"
                    className="fixed inset-0 z-50 grid place-items-center bg-bg text-sm text-text-muted"
                  >
                    {t('onboarding.starting')}
                  </div>
                }
              >
                <OnboardingWizard
                  onClose={() => {
                    setOnboardingOpen(false);
                  }}
                />
              </Suspense>
            ) : null}
            {firstRun.open ? (
              <Suspense
                fallback={
                  <div
                    role="status"
                    className="fixed inset-0 z-50 grid place-items-center bg-bg text-sm text-text-muted"
                  >
                    {t('onboarding.starting')}
                  </div>
                }
              >
                <FirstRunSetup
                  onClose={firstRun.close}
                  profileRequired={firstRun.status?.required ?? true}
                  routeRequired={firstRun.status?.routeRequired ?? false}
                />
              </Suspense>
            ) : null}
            {/* 37F plan 15: the conditional-mount idiom above (onboarding/profile wizards) — mounted
          only while open, so ShareModal's internal state resets to 'idle' fresh every time
          (D-01: never resumes a stale tier selection or a previous mint's state). */}
            {shareModalState === 'open' ? (
              <ShareModal threadId={activeThreadId} onClose={closeShare} />
            ) : null}
            <SystemUpdateLayer suppressed={onboardingOpen || firstRun.open} />
          </div>
        </WorkerWatchProvider>
      </SidePanelContext.Provider>
    </SystemUpdateProvider>
  );
}
