import { useEffect, useRef, useState, type ReactNode } from 'react';
import { ThreadPrimitive, useAuiEvent, type ThreadMessageLike } from '@assistant-ui/react';
import type { ThreadOpenAt } from './ExternalStoreChat_props';
import { messageIdAtSeq } from './messageSeq';
import { BackToLatest, ThreadScrollToEnd } from './ThreadScrollToEnd';
import { THREAD_ATTRIBUTE, useHeldCard } from './useHeldCard';

/** How long the message a search hit opened stays marked ([data-search-hit], motion.css). */
const SEARCH_HIT_MARK_MS = 2400;
/** How many frames to wait for the matched message to reach the DOM (about half a second). */
const FIND_FRAMES = 30;

interface ThreadViewportProps {
  readonly className: string;
  readonly openAt: ThreadOpenAt | undefined;
  readonly messages: readonly ThreadMessageLike[];
  /** This thread's history has loaded. */
  readonly historyReady: boolean;
  /** The card waiting on the operator: the run is parked, so nothing below it is followed. It is at
   *  the end of the chat, so not on screen beside turns of the past. */
  readonly leadCard: string | undefined;
  /** The run on screen was going on before the reader came down to it: they stay where they are. */
  readonly cameToRun?: boolean;
  /** The arrow's press, besides the scroll to the last message. */
  readonly onToEnd?: () => void;
  /** Set on turns of the past, which have no end to follow. */
  readonly onBackToLatest?: (() => void) | undefined;
  /** The composer's box, for the focus of a press that goes back to the latest. */
  readonly input?: HTMLElement | null;
  readonly children: ReactNode;
}

// The thread's scroll container. assistant-ui keeps it at the bottom: it jumps there when the
// history loads and follows every content resize while it is there
// (useThreadViewportAutoScroll, @assistant-ui/react 0.15). A thread opened on a search hit
// turns that off, brings the matched message into view and marks it, then hands the viewport
// back when the next run starts, which jumps to the bottom as every run does.
export function ThreadViewport({
  className,
  openAt,
  messages,
  historyReady,
  leadCard,
  cameToRun = false,
  onToEnd,
  onBackToLatest,
  input = null,
  children,
}: ThreadViewportProps) {
  const viewportRef = useRef<HTMLDivElement>(null);
  const [released, setReleased] = useState<ThreadOpenAt>();
  useAuiEvent('thread.runStart', () => {
    if (!cameToRun) setReleased(openAt);
  });
  const pending = openAt !== undefined && openAt !== released;
  const targetId = pending && historyReady ? messageIdAtSeq(messages, openAt.seq) : undefined;
  // A hit on a turn the thread does not draw has nothing to hold the view on.
  const holding = pending && (!historyReady || targetId !== undefined);
  const atEnd = onBackToLatest === undefined;
  // An empty chat has no end to follow: what it offers is read from the top.
  const toBottom = !holding && leadCard === undefined && messages.length > 0 && atEnd;
  const viewportKey = openAt?.nonce ?? 0;
  useHeldCard({ viewportRef, viewportKey, leadCard, ready: historyReady && !holding && atEnd });

  useEffect(() => {
    const viewport = viewportRef.current;
    if (!pending || !historyReady || viewport === null) return;
    let target: HTMLElement | undefined;
    let frames = 0;
    // The runtime draws the messages a commit after they reach it, so the matched one is
    // looked for on each frame until it is there.
    const open = () => {
      target = messageElement(viewport, targetId);
      if (target === undefined && targetId !== undefined && frames++ < FIND_FRAMES) {
        frame = requestAnimationFrame(open);
        return;
      }
      if (target === undefined) {
        viewport.scrollTo({ top: viewport.scrollHeight });
        return;
      }
      // Marked first, so the scroll honours the mark's scroll-margin and keeps the ring in
      // view. A message taller than the viewport opens at its top, where reading starts.
      target.setAttribute('data-search-hit', '');
      const block = target.offsetHeight > viewport.clientHeight ? 'start' : 'center';
      target.scrollIntoView({ block });
    };
    let frame = requestAnimationFrame(open);
    const unmark = setTimeout(() => target?.removeAttribute('data-search-hit'), SEARCH_HIT_MARK_MS);
    return () => {
      cancelAnimationFrame(frame);
      clearTimeout(unmark);
      target?.removeAttribute('data-search-hit');
    };
  }, [pending, historyReady, targetId, openAt]);

  // The button goes away with its press, and would leave a keyboard's focus on nothing.
  const takesFocus = useRef(false);
  useEffect(() => {
    const viewport = viewportRef.current;
    if (!atEnd || !takesFocus.current || viewport === null) return;
    takesFocus.current = false;
    if (input !== null && !input.matches(':disabled')) {
      input.focus();
      return;
    }
    viewport.tabIndex = -1;
    viewport.focus({ preventScroll: true });
  }, [atEnd, input]);

  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <ThreadPrimitive.Viewport
        // A new viewport for every hit: assistant-ui can still owe a jump to the bottom from
        // an earlier thread (one that never overflowed never settles it), and it takes that
        // jump on the next content resize whatever autoScroll says. A fresh one owes nothing.
        key={viewportKey}
        ref={viewportRef}
        {...{ [THREAD_ATTRIBUTE]: '' }}
        className={className}
        // With a card pending nothing takes the reader to the bottom, so the thread opens, and
        // stays, at the card (useHeldCard): autoScroll off, because the follow runs on the resize
        // the card's arrival causes (followGrowth, @assistant-ui/store thread-viewport-auto-scroll),
        // and no jump on open or on a thread switch. They come back when the card is answered.
        autoScroll={toBottom}
        scrollToBottomOnInitialize={toBottom}
        scrollToBottomOnThreadSwitch={toBottom}
        scrollToBottomOnRunStart={!cameToRun}
      >
        {children}
      </ThreadPrimitive.Viewport>
      {/* Not while a card waits: the button would lie over the card's answers. */}
      {atEnd && leadCard === undefined ? <ThreadScrollToEnd onPress={onToEnd} /> : null}
      {atEnd ? null : (
        <BackToLatest
          cardWaits={leadCard !== undefined}
          onPress={(event) => {
            // 0 is the keyboard: a finger's press would open the phone's.
            takesFocus.current = event.detail === 0;
            onBackToLatest();
          }}
        />
      )}
    </div>
  );
}

function messageElement(viewport: HTMLElement, id: string | undefined): HTMLElement | undefined {
  return Array.from(viewport.querySelectorAll<HTMLElement>('[data-message-id]')).find(
    (element) => element.dataset.messageId === id,
  );
}
