import { useContext, useEffect, useRef, type ReactNode } from 'react';
import { ThreadScrollContext } from '../chat/ThreadScrollContext';

// Scrolls the thread, and nothing above it, the least that shows the card; a card taller than
// the thread shows its top, where reading starts.
function scrollNearest(viewport: HTMLElement, card: HTMLElement) {
  const view = viewport.getBoundingClientRect();
  const box = card.getBoundingClientRect();
  const above = box.top - view.top;
  const below = box.bottom - view.bottom;
  if (above < 0) viewport.scrollTop += above;
  else if (below > 0) viewport.scrollTop += Math.min(below, above);
}

interface ScrolledIntoViewProps {
  /** The first card waiting on the operator: the one the reader starts at. */
  readonly lead: boolean;
  readonly children: ReactNode;
}

// The lead card is brought on screen once, when the thread has settled (its history is drawn,
// no search hit holds the view): a card that arrives while the reader is up the thread, or
// while a reply streams, and a thread opened or reloaded with a card waiting.
export function ScrolledIntoView({ lead, children }: ScrolledIntoViewProps) {
  const ref = useRef<HTMLDivElement>(null);
  const placed = useRef(false);
  const thread = useContext(ThreadScrollContext);
  const viewport = thread?.viewportRef.current;
  const ready = thread?.ready === true;
  useEffect(() => {
    if (!lead || !ready || placed.current || !viewport || !ref.current) return;
    placed.current = true;
    // assistant-ui owes the bottom a jump on the next content resize until the reader scrolls
    // by hand (intent, in @assistant-ui/store thread-viewport-auto-scroll: a thread that did not
    // overflow when it opened never settles it) and takes it whatever autoScroll says. A wheel
    // event is the reader's own signal that cancels that debt; this is the one it offers.
    viewport.dispatchEvent(new WheelEvent('wheel'));
    scrollNearest(viewport, ref.current);
  }, [lead, ready, viewport]);
  return <div ref={ref}>{children}</div>;
}
