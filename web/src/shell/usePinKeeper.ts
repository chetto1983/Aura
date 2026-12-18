import { useEffect, useMemo, useRef } from 'react';
import type { PinKeeper, PinsState } from '../chat/artifacts/pins/usePins';
import type { SidePanelTenant } from './useSidePanel';

/**
 * Keeps the artifact tenant's unsent pins above the desktop/drawer split: crossing the `lg`
 * breakpoint swaps the panel for the drawer, which remounts the view, and the pins must not go
 * with it. They go where the slot lets the artifact go: another tenant or version, a conversation
 * change, a close that went through. Going down to the drawer with pins opens it, so they stay in
 * sight. Comment mode ends on the swap.
 */
export function usePinKeeper(
  tenant: SidePanelTenant | null,
  isDesktop: boolean,
  overlayOpen: boolean,
  openOverlay: () => void,
): PinKeeper {
  const kept = useRef<PinsState | null>(null);
  const assetId = tenant?.kind === 'artifact' ? tenant.assetId : null;

  useEffect(() => {
    if (kept.current?.assetId !== assetId) kept.current = null;
  }, [assetId]);

  const wasDesktop = useRef(isDesktop);
  useEffect(() => {
    const wentDown = wasDesktop.current && !isDesktop;
    wasDesktop.current = isDesktop;
    const pinned = kept.current !== null && kept.current.picks.length > 0;
    if (wentDown && pinned && !overlayOpen) openOverlay();
  }, [isDesktop, openOverlay, overlayOpen]);

  return useMemo(
    () => ({
      load: (id) => (kept.current?.assetId === id ? kept.current : null),
      save: (state) => {
        kept.current = state;
      },
    }),
    [],
  );
}
