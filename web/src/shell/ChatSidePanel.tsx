import { Suspense, lazy, useCallback, useEffect, useRef, type ReactNode } from 'react';
import type { TFunction } from 'i18next';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ActivityPanel } from '../activity/ActivityPanel';
import { FollowedLinkContext } from '../activity/followedLinkContext';
import { focusIsLost } from '../a11y/focusTrap';
import { ArtifactPanelView } from '../chat/artifacts/ArtifactPanelView';
import { PreviewCloseGuardContext } from '../chat/artifacts/renderers/previewCloseGuardContext';
import { useHeldClose } from '../chat/artifacts/renderers/useHeldClose';
import { BrowserLiveView } from '../browserLive/BrowserLiveView';
import { Drawer } from './Drawer';
import { SIDE_PANEL_IDS, type SidePanelTenant } from './useSidePanel';
import type { CloseIntent } from './useSurfaceRestore';
import { Button } from '@/components/ui/button';
import { ResizableHandle, ResizablePanel } from '@/components/ui/resizable';

// The slot after the chat, rendered for whichever tenant useSidePanel holds: a ResizablePanel
// mounted AFTER chat-workspace on desktop (react-resizable-panels v4 infers the order from
// registration order), the shared Drawer below `lg`. The heavy tenants are lazy chunks that
// land only when first shown.
const ArtifactsPanel = lazy(() =>
  import('../chat/artifacts/ArtifactsPanel').then((mod) => ({ default: mod.ArtifactsPanel })),
);
const WorkerPane = lazy(() =>
  import('../chat/workers/WorkerPane').then((mod) => ({ default: mod.WorkerPane })),
);

interface SidePanelProps {
  readonly tenant: SidePanelTenant;
  readonly conversationId: string;
}

function panelTitle(tenant: SidePanelTenant, t: TFunction): string {
  switch (tenant.kind) {
    case 'list':
      return t('artifacts.title');
    case 'activity':
      return t('activity.title');
    case 'worker':
      return t('swarm.pane.title');
    case 'browser':
      return t('browserLive.title');
    case 'artifact':
      return tenant.fileName;
  }
}

function resizeKey(tenant: SidePanelTenant): string {
  switch (tenant.kind) {
    case 'list':
      return 'shell.resizeArtifacts';
    case 'activity':
      return 'activity.resize';
    case 'worker':
      return 'shell.resizeWorker';
    case 'browser':
      return 'browserLive.panel.resize';
    case 'artifact':
      return 'shell.resizeArtifact';
  }
}

interface PanelCallbacks {
  readonly onClose: () => void;
  /** Opens the scheduler board: where "see all activity" goes. */
  readonly onOpenBoard: () => void;
  /** Reopens the list: where an artifact picked from it goes back to. */
  readonly onShowList: () => void;
}

/** What the phone's panel adds: the cost line, at the end of the activity. */
interface PhonePanel {
  readonly footer: ReactNode;
}

// Only this component mounts the live view, and only while the browser is the tenant: replacing
// or closing the tenant unmounts it, which closes its stream and gives back take-control.
function TenantContent({
  tenant,
  conversationId,
  onClose,
  onOpenBoard,
  phone,
}: SidePanelProps &
  Pick<PanelCallbacks, 'onClose' | 'onOpenBoard'> & { readonly phone?: PhonePanel }) {
  const { t } = useTranslation();
  return (
    <Suspense fallback={null}>
      {tenant.kind === 'list' ? (
        <ArtifactsPanel threadId={conversationId} onClose={onClose} />
      ) : tenant.kind === 'activity' ? (
        <ActivityPanel
          onClose={onClose}
          onOpenBoard={onOpenBoard}
          {...(phone === undefined ? {} : { phone })}
        />
      ) : tenant.kind === 'worker' ? (
        <WorkerPane conversationId={conversationId} childId={tenant.childId} onClose={onClose} />
      ) : tenant.kind === 'artifact' ? (
        <ArtifactPanelView
          artifact={tenant}
          from={tenant.from}
          conversationId={conversationId}
          onClose={onClose}
        />
      ) : (
        <BrowserLiveView
          key={`${tenant.session}:${String(tenant.epoch)}`}
          session={tenant.session}
          className="h-full"
          actions={
            <Button
              type="button"
              variant="ghost"
              size="icon"
              aria-label={t('browserLive.panel.close')}
              onClick={onClose}
              className="text-text-muted hover:bg-surface-2 hover:text-text"
            >
              <X data-icon="icon" aria-hidden="true" focusable="false" />
            </Button>
          }
        />
      )}
    </Suspense>
  );
}

const SIZES = {
  list: { defaultSize: '19rem', minSize: '16rem', maxSize: '32rem' },
  activity: { defaultSize: '19rem', minSize: '16rem', maxSize: '32rem' },
  worker: { defaultSize: '24rem', minSize: '18rem', maxSize: '40rem' },
  browser: { defaultSize: '50%', minSize: '24rem' },
  artifact: { defaultSize: '50%', minSize: '24rem' },
} as const;

// The drawer below `lg` traps and restores focus itself; the desktop panel does it here, only for
// the artifact: focus goes into the panel when it opens, and back to what opened it on close, but
// only if focus was lost with the panel. A list-opened artifact has no surviving opener (the row
// unmounts) and Safari does not focus a clicked button: in both cases `opener` is the body and
// nothing is restored. Focus after a version step is ArtifactPanelView's, shared with the drawer.
function useArtifactFocus(isArtifact: boolean, onEscape: () => void) {
  const panel = useRef<HTMLElement>(null);
  const escapeRef = useRef(onEscape);
  useEffect(() => {
    escapeRef.current = onEscape;
  }, [onEscape]);
  useEffect(() => {
    const element = panel.current;
    if (!isArtifact || element === null) return;
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    element.focus({ preventScroll: true });
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented) return;
      event.preventDefault();
      escapeRef.current();
    };
    element.addEventListener('keydown', onKeyDown);
    return () => {
      element.removeEventListener('keydown', onKeyDown);
      if (focusIsLost() && opener?.isConnected && opener !== document.body) opener.focus();
    };
  }, [isArtifact]);
  return panel;
}

export function SidePanelResizable({
  tenant,
  conversationId,
  onClose,
  onOpenBoard,
  onShowList,
}: SidePanelProps & PanelCallbacks) {
  const { t } = useTranslation();
  const id = SIDE_PANEL_IDS[tenant.kind];
  const closeArtifact = tenant.kind === 'artifact' && tenant.from === 'list' ? onShowList : onClose;
  // Pins an operator has not sent are lost by closing the artifact: every route that closes it,
  // here and in the drawer (✕, Escape, backdrop), goes through this one hold. Another tenant or
  // conversation replaces the artifact and discards them unasked.
  const { guard, requestClose } = useHeldClose(closeArtifact);
  const panel = useArtifactFocus(tenant.kind === 'artifact', requestClose);
  return (
    <>
      <ResizableHandle
        key={`${id}-resizer`}
        id={`${id}-resizer`}
        aria-label={t(resizeKey(tenant))}
        className="shell-nav-resize-handle"
        withHandle
      />
      <ResizablePanel
        key={id}
        id={id}
        {...SIZES[tenant.kind]}
        {...(tenant.kind === 'browser' || tenant.kind === 'artifact'
          ? {}
          : { groupResizeBehavior: 'preserve-pixel-size' })}
        className="h-full min-h-0"
      >
        <aside
          ref={panel}
          aria-label={panelTitle(tenant, t)}
          tabIndex={tenant.kind === 'artifact' ? -1 : undefined}
          className="flex h-full min-h-0 flex-col border-l border-border bg-surface outline-none"
        >
          <PreviewCloseGuardContext.Provider value={guard}>
            <TenantContent
              tenant={tenant}
              conversationId={conversationId}
              onClose={tenant.kind === 'artifact' ? requestClose : onClose}
              onOpenBoard={onOpenBoard}
            />
          </PreviewCloseGuardContext.Provider>
        </aside>
      </ResizablePanel>
    </>
  );
}

// Below `lg` the slot is routed through useSurfaceRestore's overlay slot, so it obeys "one heavy
// overlay at a time" against the nav drawer. The Drawer has its own close control, except for
// the browser, the artifact and the activity panel, whose views carry the close in their header
// (as on desktop); the dialog keeps its accessible name from the title.
export function SidePanelDrawer({
  open,
  tenant,
  conversationId,
  onClose,
  onOpenBoard,
  onShowList,
  phone,
}: {
  readonly open: boolean;
  /** Below the phone breakpoint the activity and the list are sheets, the rest full pages. */
  readonly phone?: PhonePanel | undefined;
  readonly tenant: SidePanelTenant | null;
  readonly conversationId: string;
  readonly onClose: (intent: CloseIntent) => void;
  readonly onOpenBoard: () => void;
  readonly onShowList: () => void;
}) {
  const { t } = useTranslation();
  // The Drawer's close says how it was asked (a swipe from a list-opened artifact is not "back").
  const intent = useRef<CloseIntent | undefined>(undefined);
  const closeNow = useCallback(() => {
    if (tenant?.kind === 'artifact' && tenant.from === 'list' && intent.current !== 'swipe') {
      onShowList();
    } else {
      onClose(intent.current ?? 'explicit');
    }
  }, [tenant, onClose, onShowList]);
  const { guard, requestClose } = useHeldClose(closeNow);
  const ask = (asked: CloseIntent) => {
    intent.current = asked;
    if (tenant?.kind === 'artifact') requestClose();
    else closeNow();
  };
  if (tenant === null) return null;
  const page = tenant.kind === 'browser' || tenant.kind === 'artifact';
  const sheet = phone !== undefined && (tenant.kind === 'activity' || tenant.kind === 'list');
  const ownHeader = page || sheet || tenant.kind === 'activity';
  return (
    <Drawer
      open={open}
      side={sheet ? 'bottom' : 'right'}
      wide={page || (phone !== undefined && tenant.kind === 'worker')}
      tall={sheet && tenant.kind === 'activity'}
      hideHeader={ownHeader}
      contentKey={tenant.kind}
      title={panelTitle(tenant, t)}
      onClose={(asked) => {
        ask(asked ?? 'explicit');
      }}
    >
      <PreviewCloseGuardContext.Provider value={guard}>
        {/* The drawer covers where a link leads: it goes, without bringing the nav back. */}
        <FollowedLinkContext.Provider
          value={() => {
            onClose('swipe');
          }}
        >
          <TenantContent
            tenant={tenant}
            conversationId={conversationId}
            onClose={() => {
              ask('explicit');
            }}
            onOpenBoard={onOpenBoard}
            {...(phone === undefined ? {} : { phone })}
          />
        </FollowedLinkContext.Provider>
      </PreviewCloseGuardContext.Provider>
    </Drawer>
  );
}
