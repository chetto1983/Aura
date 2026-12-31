import { useCallback, useEffect, useRef, type ReactNode } from 'react';
import { createPortal } from 'react-dom';
import { X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { focusFirstDescendant, focusFirstWhenLost, trapTabKey } from '../a11y/focusTrap';
import { useCloseRequest } from './useCloseRequest';
import { useEdgeSwipe } from './useEdgeSwipe';
import { useScrollLock } from './useScrollLock';
import { useSheetDrag } from './useSheetDrag';
import { useVisibleArea } from './useVisibleArea';
import { Button } from '@/components/ui/button';

/**
 * §3.1c distinguishes an explicit dismiss (close button / Esc / Back / backdrop tap → restore
 * the remembered nav) from a swipe-dismiss (do NOT restore). The arg is optional so existing
 * call sites stay backward-compatible.
 */
export type DrawerCloseIntent = 'explicit' | 'swipe';

export interface DrawerProps {
  readonly open: boolean;
  readonly title: string;
  /** 'bottom' is a sheet: as high as its content up to 85% of the page, dragged down to close. */
  readonly side: 'left' | 'right' | 'bottom';
  /** Full width on a phone, for a tenant that is a page rather than a menu. */
  readonly wide?: boolean;
  /** A sheet that stays 85% high, so that it does not move when what it lists shrinks. */
  readonly tall?: boolean;
  /** For a tenant whose own header already holds the title and a close control. */
  readonly hideHeader?: boolean;
  /** Names what the drawer shows: a new one while open gets focus, as opening does. */
  readonly contentKey?: string;
  readonly onClose: (intent?: DrawerCloseIntent) => void;
  readonly children: ReactNode;
}

// The open drawers, the last on top: a drawer opened over another takes the keys until it closes.
const layers: symbol[] = [];

export function Drawer({
  open,
  title,
  side,
  wide = false,
  tall = false,
  hideHeader = false,
  contentKey,
  onClose,
  children,
}: DrawerProps) {
  const { t } = useTranslation();
  const panelRef = useRef<HTMLDivElement>(null);
  const onCloseRef = useRef(onClose);
  useScrollLock(open);
  useCloseRequest(open, () => {
    onClose('explicit');
  });
  const closeBySwipe = () => {
    onClose('swipe');
  };
  const sheet = side === 'bottom';
  const { ref: swipeRef } = useEdgeSwipe(
    side === 'left'
      ? { isLeftOpen: open, onLeftClose: closeBySwipe }
      : { isRightOpen: open && !sheet, onRightClose: closeBySwipe },
  );
  const dragRef = useSheetDrag(sheet, closeBySwipe);
  const area = useVisibleArea(open && sheet);
  const setPanel = useCallback(
    (node: HTMLDivElement | null) => {
      panelRef.current = node;
      swipeRef(node);
      dragRef(node);
    },
    [dragRef, swipeRef],
  );

  useEffect(() => {
    onCloseRef.current = onClose;
  }, [onClose]);

  useEffect(() => {
    if (!open) return;
    const panel = panelRef.current;
    const returnFocus =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;
    focusFirstDescendant(panel);
    // A sheet with no header of the drawer's own has nothing to focus while its tenant loads: the
    // focus leaves the opener, behind the dialog, and goes to the first control that lands.
    let stopWaiting: (() => void) | undefined;
    const isSheet = panel?.querySelector('[data-sheet-handle]') != null;
    if (panel !== null && isSheet && !panel.contains(document.activeElement)) {
      returnFocus?.blur();
      stopWaiting = focusFirstWhenLost(panel);
    }

    const layer = Symbol();
    layers.push(layer);

    function onKeyDown(event: KeyboardEvent) {
      if (event.defaultPrevented || layers.at(-1) !== layer) return;
      if (event.key === 'Escape') {
        event.preventDefault();
        onCloseRef.current('explicit');
        return;
      }
      trapTabKey(event, panel);
    }

    document.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('keydown', onKeyDown);
      layers.splice(layers.indexOf(layer), 1);
      stopWaiting?.();
      returnFocus?.focus();
    };
  }, [open]);

  // New content in an open drawer unmounts the control that had focus. The [open] effect does
  // not run again (it would recapture the opener), so focus goes to the first control here.
  const shownKey = useRef(contentKey);
  useEffect(() => {
    const changed = shownKey.current !== contentKey;
    shownKey.current = contentKey;
    const panel = panelRef.current;
    if (!open || !changed || panel === null) return undefined;
    return focusFirstWhenLost(panel);
  }, [open, contentKey]);

  if (!open) return null;

  return createPortal(
    <div
      className="fixed inset-0 z-50 lg:hidden"
      role="presentation"
      style={area && { ...area, bottom: 'auto' }}
    >
      <button
        type="button"
        aria-label={t('shell.closePanel')}
        className="absolute inset-0 cursor-default bg-bg/70 backdrop-blur-sm"
        onClick={() => {
          onClose('explicit');
        }}
      />
      <div
        ref={setPanel}
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className={`absolute flex flex-col overflow-hidden border-border bg-surface shadow-[var(--shadow-drawer)] ${
          sheet
            ? `inset-x-0 bottom-0 ${
                area ? `max-h-full ${tall ? 'h-full' : ''}` : tall ? 'h-[85dvh]' : 'max-h-[85dvh]'
              } rounded-t-xl border-t pb-[env(safe-area-inset-bottom)]`
            : `top-0 h-[100dvh] ${side === 'left' ? 'left-0' : 'right-0'} ${
                wide ? 'w-full' : `w-[min(22rem,88vw)] ${side === 'left' ? 'border-r' : 'border-l'}`
              }`
        }`}
      >
        {sheet ? (
          <div
            data-sheet-handle
            data-testid="sheet-handle"
            aria-hidden="true"
            className="flex h-6 shrink-0 touch-none items-center justify-center"
          >
            <span className="h-1 w-10 rounded-full bg-border-strong" />
          </div>
        ) : null}
        {hideHeader ? null : (
          <div
            data-sheet-handle={sheet ? true : undefined}
            className="flex min-h-14 items-center justify-between gap-3 border-b border-border px-3"
          >
            <h2 className="font-display text-base text-text">{title}</h2>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              onClick={() => {
                onClose('explicit');
              }}
              aria-label={t('shell.closePanel')}
              className="text-text-muted hover:bg-surface-2 hover:text-text"
            >
              <X data-icon="icon" aria-hidden="true" focusable="false" />
            </Button>
          </div>
        )}
        <div
          data-testid={sheet ? 'sheet-content' : undefined}
          data-sheet-scroller={sheet ? true : undefined}
          className={`min-h-0 overflow-y-auto ${sheet ? 'flex-auto overscroll-contain' : 'flex-1'}`}
        >
          {children}
        </div>
      </div>
    </div>,
    document.body,
  );
}
