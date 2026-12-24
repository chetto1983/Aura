import { useEffect, useRef } from 'react';
import { hasUnsentPins } from '../chat/artifacts/pins/usePins';
import type { SidePanelTenant } from './useSidePanel';

/** Going below `lg` swaps the panel for its drawer, which is closed: with unsent pins it opens, so
 * that they stay in sight. */
export function usePinsInSight(
  tenant: SidePanelTenant | null,
  isDesktop: boolean,
  overlayOpen: boolean,
  openOverlay: () => void,
): void {
  const assetId = tenant?.kind === 'artifact' ? tenant.assetId : null;
  const wasDesktop = useRef(isDesktop);
  useEffect(() => {
    const wentDown = wasDesktop.current && !isDesktop;
    wasDesktop.current = isDesktop;
    if (wentDown && !overlayOpen && assetId !== null && hasUnsentPins(assetId)) openOverlay();
  }, [assetId, isDesktop, openOverlay, overlayOpen]);
}
