import {
  useEffect,
  useRef,
  type KeyboardEvent,
  type MouseEvent,
  type PointerEvent,
  type RefObject,
} from 'react';
import { useTranslation } from 'react-i18next';
import {
  keyEvent,
  mouseEvent,
  textEvents,
  toViewport,
  toViewportEdge,
  touchEvent,
  wheelEvent,
  type FrameMeta,
  type TouchPoint,
} from './liveInput';
import type { LiveEvent } from './useBrowserLive';
import { cn } from '@/lib/utils';

interface BrowserStageProps {
  readonly frame: string | null;
  readonly meta: FrameMeta | null;
  /** How much of the picture's width is the page: the rest is cut. */
  readonly share: number;
  /** The person holds the page: only then does a finger, a mouse or a key reach it. */
  readonly driving: boolean;
  readonly dimmed: boolean;
  /** What the phone's keyboard may cover without shrinking it. */
  readonly height: number | undefined;
  readonly send: (event: LiveEvent) => void;
  /** The field that brings up a phone's keyboard. */
  readonly softKeys: RefObject<HTMLInputElement | null>;
}

/**
 * The page's picture, as wide as the space and from its top, and what a person does on it. The
 * picture is the page itself: a point on it is a point on the page at one scale.
 */
export function BrowserStage({
  frame,
  meta,
  share,
  driving,
  dimmed,
  height,
  send,
  softKeys,
}: BrowserStageProps) {
  const { t } = useTranslation();
  const stage = useRef<HTMLDivElement>(null);
  const picture = useRef<HTMLImageElement>(null);
  const pointAt = (e: MouseEvent, map: typeof toViewport) => {
    const box = picture.current?.getBoundingClientRect();
    if (!driving || !box || !meta) return null;
    const shown = { left: box.left, top: box.top, width: box.width * share, height: box.height };
    return map(e.clientX, e.clientY, shown, { deviceWidth: meta.deviceWidth * share });
  };
  const locate = (e: MouseEvent) => pointAt(e, toViewport);
  const finger = useFingers(driving, send, (e, inside) =>
    pointAt(e, inside ? toViewport : toViewportEdge),
  );

  useEffect(() => {
    if (!driving) return undefined;
    const keys = softKeys.current;
    stage.current?.focus({ preventScroll: true });
    return () => keys?.blur();
  }, [driving, softKeys]);

  const onMouse = (eventType: 'mousePressed' | 'mouseReleased') => (e: MouseEvent<HTMLElement>) => {
    const point = locate(e);
    if (!point) return;
    // preventDefault stops the image drag, and with it the focus a click would give the stage,
    // so the stage takes focus itself: otherwise the keys typed after a click go nowhere.
    e.preventDefault();
    e.currentTarget.focus();
    send(mouseEvent(eventType, point, e.button, e));
  };
  const onKey = (eventType: 'keyDown' | 'keyUp') => (e: KeyboardEvent) => {
    if (!driving || e.nativeEvent.isComposing) return;
    e.preventDefault();
    send(keyEvent(e, eventType));
  };

  return (
    // A remote browser is an application surface: every key and click belongs to the page it
    // shows, so the stage takes focus and input the way a canvas-based remote desktop does.
    // oxlint-disable-next-line jsx-a11y/no-noninteractive-element-interactions
    <div
      ref={stage}
      role="application"
      // A flick on the page's picture must not close the panel.
      data-no-swipe
      // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- the stage must take keyboard focus
      tabIndex={0}
      aria-label={t('browserLive.stageLabel')}
      onMouseDown={onMouse('mousePressed')}
      onMouseUp={onMouse('mouseReleased')}
      onContextMenu={(e) => {
        e.preventDefault();
      }}
      onWheel={(e) => {
        const point = locate(e);
        if (point) send(wheelEvent(point, e.deltaX, e.deltaY));
      }}
      onPointerDown={finger.down}
      onPointerMove={finger.move}
      onPointerUp={finger.up}
      onPointerCancel={finger.cancel}
      onKeyDown={onKey('keyDown')}
      onKeyUp={onKey('keyUp')}
      onPaste={(e) => {
        e.preventDefault();
        if (driving) for (const ev of textEvents(e.clipboardData.getData('text/plain'))) send(ev);
      }}
      style={height === undefined ? undefined : { height: `${String(height)}px` }}
      className={cn(
        'relative min-h-full outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset',
        driving ? 'touch-none overflow-hidden' : 'overflow-x-hidden overflow-y-auto',
      )}
    >
      {frame === null ? null : (
        <img
          ref={picture}
          src={frame}
          alt={t('browserLive.frameAlt')}
          draggable={false}
          style={{ width: `${String(100 / share)}%` }}
          className={cn('block h-auto max-w-none select-none', dimmed && 'opacity-60')}
        />
      )}
      <input
        ref={softKeys}
        disabled
        onBlur={(e) => {
          e.currentTarget.disabled = true;
        }}
        aria-label={t('browserLive.keyboard')}
        tabIndex={-1}
        autoCapitalize="off"
        autoComplete="off"
        autoCorrect="off"
        spellCheck={false}
        className="pointer-events-none absolute top-0 left-0 size-px opacity-0"
        // Printable keys arrive through onInput (a phone's keyboard sends no usable key codes);
        // only editing keys go as key events. Neither may bubble to the stage and be sent twice.
        onKeyDown={(e) => {
          e.stopPropagation();
          if (e.key.length !== 1) onKey('keyDown')(e);
        }}
        onKeyUp={(e) => {
          e.stopPropagation();
          if (e.key.length !== 1) onKey('keyUp')(e);
        }}
        onInput={(e) => {
          const input = e.currentTarget;
          if (driving) for (const ev of textEvents(input.value)) send(ev);
          input.value = '';
        }}
      />
    </div>
  );
}

/** A finger that moves is heard at every frame of the screen: any longer, and it was resting. */
const MOVE_MS = 50;

/**
 * Turns the fingers on the stage into the page's touch, two at most so that a pinch goes through.
 * The browser captures a finger to where it went down, so its end is heard wherever it lifts.
 * Chrome's protocol ends a touch for all its fingers together: the first one lifted ends it, and
 * those that stay count for nothing until all are up, or lifting them would tap the page.
 */
function useFingers(
  driving: boolean,
  send: (event: LiveEvent) => void,
  locate: (e: PointerEvent, inside: boolean) => { x: number; y: number } | null,
) {
  const down = useRef(new Set<number>());
  const points = useRef(new Map<number, TouchPoint>());
  const spent = useRef(false);
  const last = useRef(0);

  useEffect(() => {
    // What was down is no longer this person's touch: whoever hands the page back lifts it.
    if (driving) return;
    points.current.clear();
    spent.current = down.current.size > 0;
  }, [driving]);

  const all = () => [...points.current.values()];
  const since = (e: PointerEvent) => {
    const took = e.timeStamp - last.current;
    last.current = e.timeStamp;
    return took;
  };
  const lift = (eventType: 'touchEnd' | 'touchCancel') => (e: PointerEvent) => {
    if (!down.current.delete(e.pointerId)) return;
    if (points.current.has(e.pointerId)) {
      points.current.clear();
      send(touchEvent(eventType, [], since(e)));
      spent.current = true;
    }
    if (down.current.size === 0) spent.current = false;
  };
  return {
    down: (e: PointerEvent) => {
      if (e.pointerType !== 'touch' || !driving) return;
      // Without this the browser follows a tap with mouse events of its own: two clicks.
      e.preventDefault();
      down.current.add(e.pointerId);
      const point = locate(e, true);
      if (point === null || spent.current || points.current.size === 2) return;
      points.current.set(e.pointerId, { ...point, id: points.current.size });
      last.current = e.timeStamp;
      send(touchEvent('touchStart', all(), 0));
    },
    move: (e: PointerEvent) => {
      const from = points.current.get(e.pointerId);
      const to = from && locate(e, false);
      if (!to || (to.x === from.x && to.y === from.y)) return;
      points.current.set(e.pointerId, { ...to, id: from.id });
      send(touchEvent('touchMove', all(), Math.min(since(e), MOVE_MS)));
    },
    up: lift('touchEnd'),
    cancel: lift('touchCancel'),
  };
}
