import { Suspense, lazy, useCallback, useEffect, useRef, useState } from 'react';
import { Menu, SquarePen } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useParams, useSearchParams } from 'react-router';
import { RuntimeFooter } from './chat/RuntimeFooter';
import { ConversationSidebar } from './conversations/ConversationSidebar';
import { PostaWorkspace } from './mail/PostaWorkspace';
import { DocumentsPending } from './documents/DocumentsPhoneBar';
import { BottomDock } from './shell/BottomDock';
import { Drawer } from './shell/Drawer';
import { MobileAppSidebar } from './shell/MobileAppSidebar';
import { ShellHeader } from './shell/ShellHeader';
import type { SurfaceIntent } from './shell/modes';
import { MODES, SURFACE_LOADING, visibleModes } from './shell/modes';
import { useEdgeSwipe } from './shell/useEdgeSwipe';
import { isDocumentsAddress, useRoutedSurface } from './shell/useRoutedSurface';
import { isSettingsSectionId } from './settings/settingsSections';
import { storeSettingsSection } from './settings/useSettingsSection';
import { useSurfaceRestore } from './shell/useSurfaceRestore';
import { useCapabilities } from './admin/useAdmin';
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
import { usePushNotices } from './shell/usePushNotices';
import { useRunSignals } from './shell/useRunSignals';
import { useSharePanel } from './shell/useSharePanel';
import { ShareModal } from './chat/share/ShareModal';
import type { ThreadOpenAt } from './chat/ExternalStoreChat_props';
import { ChatActivityProvider } from './chat/presence/ChatActivityProvider';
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

const OnboardingWizard = lazy(() => import('./onboarding/OnboardingWizard'));
const FirstRunSetup = lazy(() => import('./onboarding/FirstRunSetup'));

const CHAT_SHELL_PANEL_IDS = ['chat-navigation', 'chat-workspace'];

export function AppShell() {
  const { t } = useTranslation();
  const { id: routeId } = useParams<{ id: string }>();
  const [searchParams] = useSearchParams();
  // MUSR-01 (D-03): hide the admin-only surfaces (Governance) from the nav when the signed-in
  // identity lacks identity.create. The filtering is cosmetic — the routes are gated
  // server-side by RequireCapability — but keeps a non-admin session from ever landing on a
  // control it cannot use. A non-admin asking for an admin-only page, from storage or from the
  // history, is shown the chat; until the capabilities are read, the page's own loading line.
  const { isAdmin, isLoading: capabilitiesLoading, contextWindow } = useCapabilities();
  const liveModes = visibleModes(MODES, isAdmin);
  const { surface, unjudged, setSurface, showAddress } = useRoutedSurface(
    liveModes,
    capabilitiesLoading,
  );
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
  // §3.1c: the mobile/tablet overlay surfaces (nav drawer + runtime sheet) are driven by
  // the one-heavy-surface intent reducer, NOT two independent booleans. At `lg` the regions
  // are permanent columns, so these only gate the portaled drawers.
  const surfaces = useSurfaceRestore();
  const closeNav = surfaces.closeNav;
  const followNotice = useCallback(
    (path: string) => {
      setSurface(isDocumentsAddress(path) ? 'documents' : 'chat', path);
      closeNav();
    },
    [closeNav, setSurface],
  );
  usePushNotices(followNotice);
  const {
    draftPrompt: composerDraftPrompt,
    requestComposerDraft,
    consumeComposerDraft,
  } = useComposerDraft(closeNav);
  // The side panel's drawer can stay open over another page.
  const packPinsIntoComposer = useCallback(
    (text: string) => {
      setSurface('chat');
      requestComposerDraft(text, true);
    },
    [requestComposerDraft, setSurface],
  );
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

  // useSidePanel owns the slot after the chat: its one tenant (the Activity panel as the desktop
  // base, the list, a worker, the browser or an artifact), desktop/mobile, the persisted choice,
  // and the dynamic panel IDs.
  const side = useSidePanel(surfaces, CHAT_SHELL_PANEL_IDS, activeThreadId, packPinsIntoComposer);
  const { autoOpen, close: closeSidePanel, open: openSide, isDesktop: sideIsDesktop } = side;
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
  const showList = useCallback(() => {
    openSide({ kind: 'list' });
  }, [openSide]);
  const openGovernance = useCallback(() => {
    // A desktop's panel leaves with the chat; closing it would store it as collapsed by the person.
    if (!sideIsDesktop) closeSidePanel();
    setSurface('governance');
  }, [closeSidePanel, setSurface, sideIsDesktop]);

  // 37F plan 14: useSharePanel owns the share modal's open/closed state (not persisted, no
  // desktop/mobile split — see useSharePanel.ts). Plan 37F-15 (below) mounts the actual
  // ShareModal via the conditional-mount idiom, gated on shareModalState.
  const { shareModalState, openShare, closeShare } = useSharePanel();

  const { onArtifact: handleArtifact } = useRunSignals(activeThreadId, () => {
    autoOpen({ kind: 'list' });
  });

  // `?settings=<section>` opens the Settings surface on one pane, then cleans the URL — the
  // same one-shot idiom as ?onboarding=1 (useFirstRunGate). Only Documents has addresses in this
  // shell, so the parameter hands the choice to the pane's own persisted selection rather than
  // becoming a route. Settings is every identity's: a member who follows a link to an admin
  // pane lands on the first pane their rail shows (useSettingsSection).
  useEffect(() => {
    const requested = searchParams.get('settings');
    if (!isSettingsSectionId(requested) || deepLinkedSettings.current) return;
    deepLinkedSettings.current = true;
    storeSettingsSection(requested);
    closeNav();
    setSurface('settings', '/', { replace: true });
  }, [closeNav, searchParams, setSurface]);

  function selectThread(id: string) {
    setSelectedId(id);
    setOpenAt(undefined);
    resetUsage();
    surfaces.closeNav();
    setSurface('chat', `/c/${encodeURIComponent(id)}`);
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
    showAddress(`/c/${encodeURIComponent(conv.ID)}`);
    return conv.ID;
  }, [activeThreadId, createConversation, showAddress]);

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
      showAddress('/', { replace: true });
    },
    [resetUsage, showAddress],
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
      setSelectedId(conv.ID);
      resetUsage();
      closeNav();
      setSurface('chat', `/c/${encodeURIComponent(conv.ID)}`);
      return true;
    } catch {
      // The mutation keeps the failure state; the current thread remains selected.
      return false;
    }
  }, [closeNav, createConversation, resetUsage, setSurface]);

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
    void startNewConversation().then((started) => {
      if (started) requestComposerDraft(text, true);
    });
  }

  // No swipe opens the navigation from `lg` up: CSS hides it there.
  const edgeSwipe = useEdgeSwipe(sideIsDesktop ? {} : { onLeftEdge: surfaces.openNav });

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

  const inDocuments = surface === 'documents';
  const waitingLine = (
    <div
      role="status"
      className={`grid place-items-center text-sm text-text-muted ${inDocuments ? 'min-h-0 flex-1' : 'h-full'}`}
    >
      {t(SURFACE_LOADING[surface])}
    </div>
  );
  const loadingLine = inDocuments ? (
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
          {unjudged ? (
            loadingLine
          ) : surface === 'studio' ? (
            <StudioWorkspace />
          ) : surface === 'graph' ? (
            <GraphExplorer />
          ) : surface === 'governance' ? (
            <GovernanceWorkspace />
          ) : surface === 'documents' ? (
            <DocumentsSurface mobileMenu={mobileNavButton} />
          ) : surface === 'board' ? (
            <BoardWorkspace onDiscuss={discussCard} />
          ) : surface === 'crm' ? (
            <CRMWorkspace />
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
                      onOpenBoard={openGovernance}
                      onShowList={showList}
                    />
                  </main>
                ) : (
                  <main className="shell-main grid min-h-0 grid-cols-1 lg:grid-cols-[minmax(0,1fr)]">
                    {posta}
                    {surface === 'posta' ? null : workspace}
                  </main>
                )}

                <BottomDock>
                  {surface === 'chat' && (
                    <RuntimeFooter
                      usageState={usageState}
                      conversationId={activeThreadId}
                      {...(contextWindow !== undefined ? { windowTokens: contextWindow } : {})}
                      {...(sessionBaseline !== undefined ? { sessionBaseline } : {})}
                    />
                  )}
                </BottomDock>

                <Drawer
                  open={surfaces.navOpen}
                  side="left"
                  title="Aura"
                  onClose={surfaces.closeNav}
                >
                  {mobileNavigation}
                </Drawer>

                {/* D-04: below `lg` the slot collapses into the shared right Drawer, routed through
          useSurfaceRestore's overlay slot so it obeys "one heavy overlay at a time" against the
          nav drawer. Opened by the same toggle; identical portal/trap/Esc UX. */}
                <SidePanelDrawer
                  open={!side.isDesktop && side.active}
                  tenant={side.tenant}
                  conversationId={activeThreadId}
                  onClose={closeSidePanel}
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
            </ChatActivityProvider>
          </WorkerWatchProvider>
        </PrepareReminderContext.Provider>
      </SidePanelContext.Provider>
    </SystemUpdateProvider>
  );
}
