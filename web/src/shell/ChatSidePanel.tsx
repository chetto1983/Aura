import { Suspense, lazy } from 'react';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { BrowserLiveView } from '../browserLive/BrowserLiveView';
import { Drawer } from './Drawer';
import { SIDE_PANEL_IDS, type SidePanelTenant } from './useSidePanel';
import type { CloseIntent } from './useSurfaceRestore';
import { Button } from '@/components/ui/button';
import { ResizableHandle, ResizablePanel } from '@/components/ui/resizable';

// The slot after the chat, rendered for whichever tenant useSidePanel holds: a ResizablePanel
// mounted AFTER chat-workspace on desktop (react-resizable-panels v4 infers the order from
// registration order), the shared right Drawer below `lg`. The heavy tenants are lazy chunks that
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

function titleKey(tenant: SidePanelTenant): string {
  switch (tenant.kind) {
    case 'list':
      return 'artifacts.title';
    case 'worker':
      return 'swarm.pane.title';
    case 'browser':
      return 'browserLive.title';
  }
}

function resizeKey(tenant: SidePanelTenant): string {
  switch (tenant.kind) {
    case 'list':
      return 'shell.resizeArtifacts';
    case 'worker':
      return 'shell.resizeWorker';
    case 'browser':
      return 'browserLive.panel.resize';
  }
}

// Only this component mounts the live view, and only while the browser is the tenant: replacing
// or closing the tenant unmounts it, which closes its stream and gives back take-control.
function TenantContent({
  tenant,
  conversationId,
  onClose,
  closeBrowserButton,
}: SidePanelProps & {
  readonly onClose: () => void;
  readonly closeBrowserButton: boolean;
}) {
  const { t } = useTranslation();
  return (
    <Suspense fallback={null}>
      {tenant.kind === 'list' ? (
        <ArtifactsPanel threadId={conversationId} onClose={onClose} />
      ) : tenant.kind === 'worker' ? (
        <WorkerPane conversationId={conversationId} childId={tenant.childId} onClose={onClose} />
      ) : (
        <BrowserLiveView
          key={tenant.session}
          session={tenant.session}
          className="h-full"
          actions={
            closeBrowserButton ? (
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
            ) : null
          }
        />
      )}
    </Suspense>
  );
}

const SIZES = {
  list: { defaultSize: '19rem', minSize: '16rem', maxSize: '32rem' },
  worker: { defaultSize: '24rem', minSize: '18rem', maxSize: '40rem' },
  browser: { defaultSize: '50%', minSize: '24rem' },
} as const;

export function SidePanelResizable({
  tenant,
  conversationId,
  onClose,
}: SidePanelProps & { readonly onClose: () => void }) {
  const { t } = useTranslation();
  const id = SIDE_PANEL_IDS[tenant.kind];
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
        {...(tenant.kind === 'browser' ? {} : { groupResizeBehavior: 'preserve-pixel-size' })}
        className="h-full min-h-0"
      >
        <aside
          aria-label={t(titleKey(tenant))}
          className="flex h-full min-h-0 flex-col border-l border-border bg-surface"
        >
          <TenantContent
            tenant={tenant}
            conversationId={conversationId}
            onClose={onClose}
            closeBrowserButton
          />
        </aside>
      </ResizablePanel>
    </>
  );
}

// Below `lg` the slot is routed through useSurfaceRestore's overlay slot, so it obeys "one heavy
// overlay at a time" against the nav drawer. The Drawer has its own close control.
export function SidePanelDrawer({
  open,
  tenant,
  conversationId,
  onClose,
}: {
  readonly open: boolean;
  readonly tenant: SidePanelTenant | null;
  readonly conversationId: string;
  readonly onClose: (intent: CloseIntent) => void;
}) {
  const { t } = useTranslation();
  if (tenant === null) return null;
  return (
    <Drawer
      open={open}
      side="right"
      wide={tenant.kind === 'browser'}
      title={t(titleKey(tenant))}
      onClose={(intent) => {
        onClose(intent ?? 'explicit');
      }}
    >
      <TenantContent
        tenant={tenant}
        conversationId={conversationId}
        onClose={() => {
          onClose('explicit');
        }}
        closeBrowserButton={false}
      />
    </Drawer>
  );
}
