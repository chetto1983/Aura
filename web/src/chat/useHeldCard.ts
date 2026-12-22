import { useLayoutEffect, useRef, type RefObject } from 'react';

/** Marks the card the thread holds in view (ThreadApprovalCards). */
export const LEAD_CARD_ATTRIBUTE = 'data-lead-card';

// Scrolls the thread, and nothing above it, the least that shows the card; a card taller than
// the thread shows its top, where reading starts.
function scrollNearest(viewport: HTMLElement, card: Element) {
  const view = viewport.getBoundingClientRect();
  const box = card.getBoundingClientRect();
  const above = box.top - view.top;
  const below = box.bottom - view.bottom;
  if (above < 0) viewport.scrollTop += above;
  else if (below > 0) viewport.scrollTop += Math.min(below, above);
}

// Keeps the lead card in view while the thread changes size around it (the history is drawn a
// commit after it loads; code, images and fonts settle later), until the reader takes over. The
// browser's scroll anchoring is not enough: it is off at the top of a thread, and not every
// browser has it.
function holdLeadCard(viewport: HTMLElement): () => void {
  // assistant-ui owes the bottom a jump until the reader scrolls by hand (intent, in
  // @assistant-ui/store thread-viewport-auto-scroll) and takes it whatever autoScroll says. A
  // wheel event is the reader's own signal that cancels that debt; this is the one it offers.
  viewport.dispatchEvent(new WheelEvent('wheel'));

  const held = { top: 0, height: 0, view: 0 };
  const place = () => {
    const card = viewport.querySelector(`[${LEAD_CARD_ATTRIBUTE}]`);
    if (card !== null) scrollNearest(viewport, card);
    held.top = viewport.scrollTop;
    held.height = viewport.scrollHeight;
    held.view = viewport.clientHeight;
  };
  const sizes = new ResizeObserver(place);
  const watch = () => {
    sizes.disconnect();
    sizes.observe(viewport);
    for (const child of viewport.children) sizes.observe(child);
  };
  const drawn = new MutationObserver(watch);
  const listening = new AbortController();
  const release = () => {
    sizes.disconnect();
    drawn.disconnect();
    listening.abort();
  };
  // A screen reader scrolls with no input event. When nothing changed size, a move the hold did
  // not make is the reader's, not the browser's clamp.
  const onScroll = () => {
    if (viewport.scrollHeight !== held.height || viewport.clientHeight !== held.view) return;
    if (Math.abs(viewport.scrollTop - held.top) > 1) release();
  };
  const options = { passive: true, signal: listening.signal };
  for (const input of ['wheel', 'pointerdown', 'keydown']) {
    viewport.addEventListener(input, release, options);
  }
  viewport.addEventListener('scroll', onScroll, options);
  drawn.observe(viewport, { childList: true });
  place();
  watch();
  return release;
}

interface HeldCard {
  readonly viewportRef: RefObject<HTMLElement | null>;
  /** Changes when the viewport element is mounted afresh. */
  readonly viewportKey: number;
  /** The card waiting on the operator, if any. */
  readonly leadCard: string | undefined;
  /** The history has loaded and no search hit holds the view. */
  readonly ready: boolean;
}

// Brings the lead card into view and holds it there. One that arrives while the reader is up
// the thread leaves them where they are.
export function useHeldCard({ viewportRef, viewportKey, leadCard, ready }: HeldCard) {
  const readerIsUp = useRef(false);
  const hadCard = useRef(false);

  useLayoutEffect(() => {
    readerIsUp.current = false;
    const viewport = viewportRef.current;
    if (!ready || viewport === null) return;
    const onScroll = () => {
      readerIsUp.current = viewport.scrollHeight - viewport.scrollTop - viewport.clientHeight > 1;
    };
    viewport.addEventListener('scroll', onScroll, { passive: true });
    return () => {
      viewport.removeEventListener('scroll', onScroll);
    };
  }, [viewportRef, viewportKey, ready]);

  useLayoutEffect(() => {
    // The card after an answered one is always shown: the reader was at the cards.
    const leaveReader = readerIsUp.current && !hadCard.current;
    hadCard.current = leadCard !== undefined;
    const viewport = viewportRef.current;
    if (leadCard === undefined || !ready || leaveReader || viewport === null) return;
    return holdLeadCard(viewport);
  }, [viewportRef, viewportKey, leadCard, ready]);
}
