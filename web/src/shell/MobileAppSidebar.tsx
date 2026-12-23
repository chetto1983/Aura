import type { ReactNode } from 'react';
import { DrawerPages } from './DrawerPages';
import { MODES, type SurfaceIntent } from './modes';

interface MobileAppSidebarProps {
  readonly activeMode: SurfaceIntent;
  readonly onModeSelect: (mode: SurfaceIntent) => void;
  readonly children: ReactNode;
  // Visible live modes (MUSR-01 capability-gated by AppShell); defaults to the full live set.
  readonly modes?: readonly SurfaceIntent[];
}

export function MobileAppSidebar({
  activeMode,
  onModeSelect,
  children,
  modes = MODES,
}: MobileAppSidebarProps) {
  return (
    <div className="flex h-full min-h-0 flex-col gap-3 bg-bg px-3 py-3 text-text">
      <DrawerPages pages={modes} active={activeMode} onSelect={onModeSelect} />

      <div className="h-px bg-border" />

      <div className="min-h-0 flex-1 overflow-hidden">{children}</div>
    </div>
  );
}
