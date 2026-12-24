import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { sendToChat } from '../chat/composer/chatSender';
import { DESKTOP_QUERY } from './breakpoints';
import type { SidePanelSlot } from './sidePanelContext';
import { usePinsInSight } from './usePinsInSight';
import type { CloseIntent, SurfaceRestore } from './useSurfaceRestore';

// The slot after the chat holds one tenant at a time: the artifact list, the activity, a worker,
// the agent's browser or one HTML artifact. The last one opened replaces the one before.
// On a desktop the activity is the base: shown whenever nothing else is held, unless the person
// collapsed it. A phone has no base, so the chat is never covered on load.
// The panel ids are dynamic (no layout-key bump): react-resizable-panels namespaces the saved
// layout per panel-id set.

export type SidePanelTenant =
  | { readonly kind: 'list' }
  | { readonly kind: 'activity' }
  | { readonly kind: 'worker'; readonly childId: string }
  | { readonly kind: 'browser'; readonly session: string; readonly epoch: number }
  | {
      readonly kind: 'artifact';
      readonly assetId: string;
      readonly fileName: string;
      readonly mimeType: string;
      /** Where closing it goes back to: the list it was picked from, or the chat's empty slot. */
      readonly from: 'chat' | 'list';
    };

/**
 * What a caller asks to show. A browser's epoch is the slot's own: every open bumps it, so the
 * view mounts afresh even for the session it already shows (a view that ended stays dead until
 * something remounts it).
 */
export type SidePanelRequest =
  | Exclude<SidePanelTenant, { kind: 'browser' }>
  | {
      readonly kind: 'browser';
      readonly session: string;
    };

export const SIDE_PANEL_IDS = {
  list: 'chat-artifacts',
  activity: 'chat-activity',
  worker: 'chat-worker',
  browser: 'chat-browser',
  artifact: 'chat-artifact',
} as const;

// DESKTOP_QUERY is the `lg` breakpoint, where the CSS collapses the chat rail: at/above it the
// slot is a ResizablePanel, below it a Drawer. Its DOM membership is decided in JS: a CSS-hidden
// panel would still claim group width.
const STORAGE_KEY = 'aura.shell.side-panel';
const RETIRED_KEYS = ['aura.shell.artifacts-open', 'aura.shell.worker-pane'];

export interface SidePanelState {
  readonly isDesktop: boolean;
  readonly tenant: SidePanelTenant | null;
  /** Visible: the desktop panel, or the mobile drawer while open. */
  readonly active: boolean;
  /** The desktop ResizablePanel is mounted. */
  readonly panelMounted: boolean;
  readonly panelIds: readonly string[];
  readonly open: (request: SidePanelRequest) => void;
  /**
   * Takes an empty slot, the list or a browser out of sight, never a worker or an artifact; a
   * browser also re-keys a browser. Once per `onceKey`.
   */
  readonly autoOpen: (request: SidePanelRequest, onceKey?: string) => void;
  /** Whether the slot shows the artifacts list, and the Activity panel: their toggles' pressed state. */
  readonly listShown: boolean;
  readonly toggleList: () => void;
  readonly activityShown: boolean;
  readonly toggleActivity: () => void;
  readonly close: (intent?: CloseIntent) => void;
  /**
   * Closes a tenant that holds nothing of the person's: all but an artifact, and the list with a
   * preview over it.
   */
  readonly closeIfEmpty: () => void;
  /** What the chat's cards and the artifact views need of the slot. */
  readonly slot: SidePanelSlot;
}

// What the slot holds. `ownerId` is the conversation a worker belongs to: it stays when the
// conversation is not yet known, and is dropped when another one becomes active.
interface Slot {
  readonly conversationId: string;
  /** What was opened; null leaves the base (a desktop's activity) or, collapsed, nothing. */
  readonly tenant: SidePanelTenant | null;
  readonly collapsed: boolean;
  readonly ownerId: string;
  readonly resetCount: number;
  readonly browserEpoch: number;
}

function useIsDesktop(): boolean {
  const [isDesktop, setIsDesktop] = useState<boolean>(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return true;
    return window.matchMedia(DESKTOP_QUERY).matches;
  });
  useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const media = window.matchMedia(DESKTOP_QUERY);
    const onChange = () => {
      setIsDesktop(media.matches);
    };
    onChange();
    media.addEventListener('change', onChange);
    return () => {
      media.removeEventListener('change', onChange);
    };
  }, []);
  return isDesktop;
}

function readStored(): { tenant: SidePanelTenant | null; ownerId: string; collapsed: boolean } {
  const base = { tenant: null, ownerId: '', collapsed: false };
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    const value: unknown = raw === null ? null : JSON.parse(raw);
    if (typeof value !== 'object' || value === null) return base;
    const collapsed = 'collapsed' in value && value.collapsed === true;
    if (!('kind' in value)) return { ...base, collapsed };
    if (value.kind === 'list') return { ...base, tenant: { kind: 'list' }, collapsed };
    if (
      value.kind === 'worker' &&
      'conversationId' in value &&
      typeof value.conversationId === 'string' &&
      'childId' in value &&
      typeof value.childId === 'string' &&
      value.childId.length > 0
    ) {
      return {
        tenant: { kind: 'worker', childId: value.childId },
        ownerId: value.conversationId,
        collapsed,
      };
    }
    return { ...base, collapsed };
  } catch {
    return base;
  }
}

// A missing key is the base panel, shown. The activity is never stored as a tenant: it is the base.
function writeStored(slot: Slot): void {
  try {
    const { tenant, collapsed } = slot;
    const flag = collapsed ? { collapsed } : {};
    if (tenant?.kind === 'list') {
      localStorage.setItem(STORAGE_KEY, JSON.stringify({ ...tenant, ...flag }));
    } else if (tenant?.kind === 'worker') {
      localStorage.setItem(
        STORAGE_KEY,
        JSON.stringify({ ...tenant, conversationId: slot.ownerId, ...flag }),
      );
    } else if (collapsed) {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(flag));
    } else {
      localStorage.removeItem(STORAGE_KEY);
    }
  } catch {
    // Persistence is best-effort; the current slot state remains authoritative.
  }
}

function removeRetiredKeys(): void {
  try {
    for (const key of RETIRED_KEYS) localStorage.removeItem(key);
  } catch {
    // Best-effort cleanup of keys nothing reads any more.
  }
}

function followConversation(slot: Slot, conversationId: string): Slot {
  if (slot.conversationId === conversationId) return slot;
  const { tenant } = slot;
  const drop =
    tenant?.kind === 'browser' ||
    tenant?.kind === 'artifact' ||
    (tenant?.kind === 'worker' && conversationId.length > 0 && slot.ownerId !== conversationId);
  return {
    conversationId,
    tenant: drop ? null : tenant,
    collapsed: slot.collapsed,
    ownerId: slot.ownerId,
    resetCount: slot.resetCount + (drop ? 1 : 0),
    browserEpoch: slot.browserEpoch,
  };
}

function initialSlot(conversationId: string): Slot {
  const stored = readStored();
  return followConversation(
    { ...stored, conversationId: '', resetCount: 0, browserEpoch: 0 },
    conversationId,
  );
}

const BASE_TENANT: SidePanelTenant = { kind: 'activity' };

// A worker is shown only under the conversation it belongs to; until the conversation is known
// (hydration) the stored one waits. Nothing held shows the base on a desktop, unless collapsed.
function shownTenant(
  slot: Slot,
  conversationId: string,
  isDesktop: boolean,
): SidePanelTenant | null {
  const held =
    slot.tenant?.kind === 'worker' &&
    !(conversationId.length > 0 && slot.ownerId === conversationId)
      ? null
      : slot.tenant;
  return held ?? (isDesktop && !slot.collapsed ? BASE_TENANT : null);
}

function tenantPanelIds(basePanelIds: readonly string[], tenant: SidePanelTenant | null) {
  return tenant === null ? basePanelIds : [...basePanelIds, SIDE_PANEL_IDS[tenant.kind]];
}

export function useSidePanel(
  surfaces: SurfaceRestore,
  basePanelIds: readonly string[],
  conversationId: string,
  showChat: () => void,
): SidePanelState {
  const isDesktop = useIsDesktop();
  const { closeOverlay, openOverlay, overlayOpen } = surfaces;
  const [stored, setSlot] = useState(() => initialSlot(conversationId));
  let slot = stored;
  if (stored.conversationId !== conversationId) {
    slot = followConversation(stored, conversationId);
    setSlot(slot);
  }
  const tenant = shownTenant(slot, conversationId, isDesktop);
  const active = tenant !== null && (isDesktop || overlayOpen);
  usePinsInSight(tenant, isDesktop, overlayOpen, openOverlay);

  const heldRef = useRef({ tenant, active });
  useEffect(() => {
    heldRef.current = { tenant, active };
  }, [tenant, active]);
  const onceKeys = useRef<Set<string>>(new Set());

  useEffect(removeRetiredKeys, []);
  useEffect(() => {
    writeStored(slot);
  }, [slot]);

  // A saved worker comes back on a phone once the conversation is known; the list and the activity never do.
  const restorePending = useRef(true);
  useEffect(() => {
    if (!restorePending.current || conversationId.length === 0) return;
    restorePending.current = false;
    if (tenant?.kind === 'worker' && !isDesktop) openOverlay();
  }, [conversationId, isDesktop, openOverlay, tenant?.kind]);

  const handledReset = useRef(0);
  useEffect(() => {
    if (handledReset.current === slot.resetCount) return;
    handledReset.current = slot.resetCount;
    if (!isDesktop && overlayOpen) closeOverlay('explicit');
  }, [closeOverlay, isDesktop, overlayOpen, slot.resetCount]);

  const show = useCallback(
    (next: SidePanelRequest) => {
      setSlot((current) => {
        const browserEpoch = current.browserEpoch + (next.kind === 'browser' ? 1 : 0);
        return {
          conversationId,
          tenant: next.kind === 'browser' ? { ...next, epoch: browserEpoch } : next,
          collapsed: next.kind === 'activity' ? false : current.collapsed,
          ownerId: conversationId,
          resetCount: current.resetCount,
          browserEpoch,
        };
      });
      if (!isDesktop && !overlayOpen) openOverlay();
    },
    [conversationId, isDesktop, openOverlay, overlayOpen],
  );

  const open = useCallback(
    (next: SidePanelRequest) => {
      if (next.kind === 'worker' && (next.childId.length === 0 || conversationId.length === 0)) {
        return;
      }
      if (next.kind === 'browser' && next.session.length === 0) return;
      show(next);
    },
    [conversationId, show],
  );

  const autoOpen = useCallback(
    (next: SidePanelRequest, onceKey?: string) => {
      if (next.kind === 'artifact') return;
      if (onceKey !== undefined) {
        if (onceKeys.current.has(onceKey)) return;
        onceKeys.current.add(onceKey);
      }
      const { tenant: held, active: shown } = heldRef.current;
      // What the operator opened stays: a worker or an artifact blocks every auto-open (an artifact
      // follows its new version itself), and a browser in sight yields only to another browser.
      const blocked =
        held?.kind === 'worker' ||
        held?.kind === 'artifact' ||
        (held?.kind === 'browser' && shown && next.kind !== 'browser');
      if (!blocked) open(next);
    },
    [open],
  );

  const baseShown = isDesktop && tenant?.kind === 'activity';
  const close = useCallback(
    (intent: CloseIntent = 'explicit') => {
      setSlot((current) => ({
        ...current,
        conversationId,
        tenant: null,
        collapsed: current.collapsed || baseShown,
      }));
      if (!isDesktop && overlayOpen) closeOverlay(intent);
    },
    [baseShown, closeOverlay, conversationId, isDesktop, overlayOpen],
  );

  const listShown = tenant?.kind === 'list' && active;
  const toggleList = useCallback(() => {
    if (listShown) close();
    else open({ kind: 'list' });
  }, [close, listShown, open]);

  const activityShown = tenant?.kind === 'activity' && active;
  const toggleActivity = useCallback(() => {
    if (activityShown) close();
    else open({ kind: 'activity' });
  }, [activityShown, close, open]);

  const previewHeld = useRef(false);
  const holdPreview = useCallback((open: boolean) => {
    previewHeld.current = open;
  }, []);
  // Counted so that a notification for this very conversation ends the chat's sheet too.
  const [asked, setAsked] = useState(0);
  const closeIfEmpty = useCallback(() => {
    setAsked((count) => count + 1);
    const kind = heldRef.current.tenant?.kind;
    if (kind === undefined || kind === 'artifact' || (kind === 'list' && previewHeld.current))
      return;
    close('swipe');
  }, [close]);

  const browserSession = tenant?.kind === 'browser' && active ? tenant.session : null;
  const coverKey = `${conversationId}/${String(overlayOpen)}/${String(asked)}`;
  const slotApi = useMemo<SidePanelSlot>(
    () => ({
      coverKey,
      shownSession: browserSession,
      openBrowser: (session) => {
        open({ kind: 'browser', session });
      },
      autoOpenBrowser: (session, onceKey) => {
        autoOpen({ kind: 'browser', session }, onceKey);
      },
      openArtifact: ({ assetId, fileName, mimeType }, from) => {
        open({ kind: 'artifact', assetId, fileName, mimeType, from });
      },
      sendToChat: (text, undelivered) => {
        if (!sendToChat(text, undelivered)) {
          // The drawer can stay open over another page, where no chat is mounted.
          showChat();
          return false;
        }
        // A phone's drawer covers the message. The operator wants the chat, not the nav drawer the
        // panel replaced: the swipe's intent.
        if (!isDesktop) close('swipe');
        return true;
      },
      holdPreview,
    }),
    [autoOpen, browserSession, close, coverKey, holdPreview, isDesktop, open, showChat],
  );

  const panelMounted = isDesktop && tenant !== null;
  return {
    isDesktop,
    tenant,
    active,
    panelMounted,
    panelIds: panelMounted ? tenantPanelIds(basePanelIds, tenant) : basePanelIds,
    open,
    autoOpen,
    listShown,
    toggleList,
    activityShown,
    toggleActivity,
    close,
    closeIfEmpty,
    slot: slotApi,
  };
}
