import { readFields, type PageFields } from './softKeyboard';

// Pure encoding for the live view of an agent-browser session (prd.md §12). The relay in the box
// speaks agent-browser's stream protocol: frames and URL updates come out, mouse, keyboard
// and touch events go in. Everything here is DOM-free so it can be mutation-tested.

/**
 * The page's viewport width in CSS pixels. The frame's height is NOT metadata.deviceHeight:
 * measured 2026-09-26, a 1280x577 viewport streamed 1280x577 JPEGs with deviceHeight 720 (the
 * emulated screen), so mapping y by it put every click about 25% too low.
 */
export interface FrameMeta {
  deviceWidth: number;
}

export type RelayMessage =
  | { kind: 'frame'; src: string; meta: FrameMeta }
  | { kind: 'size'; pageWidth: number }
  | { kind: 'url'; url: string }
  | { kind: 'fields'; fields: PageFields | null }
  | { kind: 'error'; reason: string }
  | { kind: 'other' };

/** Parses one relay line. Anything unparseable or unknown is `other`, never an exception. */
export function parseRelayLine(line: string): RelayMessage {
  let msg: unknown;
  try {
    msg = JSON.parse(line);
  } catch {
    return { kind: 'other' };
  }
  if (typeof msg !== 'object' || msg === null) return { kind: 'other' };
  const m = msg as Record<string, unknown>;
  if (m.type === 'frame' && typeof m.data === 'string') {
    const meta = m.metadata as Record<string, unknown> | undefined;
    const deviceWidth = Number(meta?.deviceWidth);
    if (!(deviceWidth > 0)) return { kind: 'other' };
    return { kind: 'frame', src: `data:image/jpeg;base64,${m.data}`, meta: { deviceWidth } };
  }
  if (m.type === 'status') {
    const pageWidth = Number(m.viewportWidth);
    return pageWidth > 0 ? { kind: 'size', pageWidth } : { kind: 'other' };
  }
  if (m.type === 'fields') return { kind: 'fields', fields: readFields(m) };
  if (m.type === 'url' && typeof m.url === 'string') return { kind: 'url', url: m.url };
  // A `url` message comes only when the page navigates. A viewer that joins an open page learns
  // its address from the tab list the stream sends on connect (measured 2026-09-27).
  if (m.type === 'tabs' && Array.isArray(m.tabs)) {
    const active = (m.tabs as unknown[]).find(
      (tab): tab is { url: string } =>
        typeof tab === 'object' &&
        tab !== null &&
        (tab as Record<string, unknown>).active === true &&
        typeof (tab as Record<string, unknown>).url === 'string',
    );
    return active ? { kind: 'url', url: active.url } : { kind: 'other' };
  }
  if (m.type === 'relay_error' && typeof m.reason === 'string')
    return { kind: 'error', reason: m.reason };
  return { kind: 'other' };
}

/** The least width of Chrome's window when the browser was opened with one. */
const WINDOW_MIN_WIDTH = 500;

/**
 * How much of a frame's width is the page. A browser that has a window takes the frames of a
 * narrower page at the window's least width, with the page at their left (measured 2026-12-31: the
 * height has no such least). `pageWidth` is what the stream's last status said: it says it at each
 * resize, before the first frame of the new size.
 */
export function pageShare(deviceWidth: number, pageWidth: number | null): number {
  const beside = deviceWidth === WINDOW_MIN_WIDTH && pageWidth !== null && pageWidth < deviceWidth;
  return beside ? pageWidth / deviceWidth : 1;
}

export interface Rect {
  left: number;
  top: number;
  width: number;
  height: number;
}

interface Point {
  x: number;
  y: number;
}

/**
 * Maps a pointer position on the displayed frame to the page's CSS pixels, or null off-frame.
 * The frame keeps its aspect ratio, so one scale, from its width, serves both axes. The scale
 * reads the page's width, never the JPEG's: a phone's frames have twice the page's pixels.
 */
export function toViewport(
  clientX: number,
  clientY: number,
  rect: Rect,
  meta: FrameMeta,
): Point | null {
  const dx = clientX - rect.left;
  const dy = clientY - rect.top;
  if (dx < 0 || dy < 0 || dx > rect.width || dy > rect.height) return null;
  return toViewportEdge(clientX, clientY, rect, meta);
}

/** The same for a finger that went down on the frame and may have left it: off-frame it stays at
 *  the nearest edge, as on a real screen. */
export function toViewportEdge(
  clientX: number,
  clientY: number,
  rect: Rect,
  meta: FrameMeta,
): Point | null {
  if (rect.width <= 0 || rect.height <= 0) return null;
  const scale = meta.deviceWidth / rect.width;
  const along = (offset: number, length: number) =>
    Math.round(Math.min(Math.max(offset, 0), length) * scale);
  return {
    x: along(clientX - rect.left, rect.width),
    y: along(clientY - rect.top, rect.height),
  };
}

/** The site a page is on, as a person names it; '' for a page that is on none. */
export function siteName(url: string): string {
  try {
    return new URL(url).hostname.replace(/^www\./, '');
  } catch {
    return '';
  }
}

export interface ModifierState {
  altKey: boolean;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
}

/** CDP's modifier bitmask: Alt=1, Ctrl=2, Meta=4, Shift=8. */
export function modifiers(e: ModifierState): number {
  return (e.altKey ? 1 : 0) | (e.ctrlKey ? 2 : 0) | (e.metaKey ? 4 : 0) | (e.shiftKey ? 8 : 0);
}

export interface KeyLike extends ModifierState {
  key: string;
  code: string;
  keyCode: number;
}

/**
 * Encodes a keyboard event. The virtual key code must be the DOM event's own keyCode: a
 * character code in its place turned '.' (46) into VK_DELETE and dropped it (measured
 * 2026-09-26, spikes/agent-browser-auth). Printable text travels only on keyDown, and never
 * while Ctrl or Meta is held, so a shortcut is not also typed. Enter carries "\r": without it
 * CDP moves no caret and submits no form (measured in the live-view E2E the same day).
 */
export function keyEvent(e: KeyLike, eventType: 'keyDown' | 'keyUp') {
  const shortcut = e.ctrlKey || e.metaKey;
  const text = e.key === 'Enter' ? '\r' : e.key.length === 1 && !shortcut ? e.key : undefined;
  return {
    type: 'input_keyboard' as const,
    eventType,
    key: e.key,
    code: e.code,
    windowsVirtualKeyCode: e.keyCode,
    modifiers: modifiers(e),
    ...(eventType === 'keyDown' && text !== undefined ? { text } : {}),
  };
}

const graphemes = new Intl.Segmenter(undefined, { granularity: 'grapheme' });
/** The longest text of a key that Chrome takes, in UTF-16 units: it refuses the whole key past it
 *  (input_handler.cc, SetKeyboardEventText). */
const KEY_TEXT = 3;

/** What one key each can write: an emoji longer than that comes to the same in its code points. */
function keyTexts(text: string): string[] {
  return Array.from(graphemes.segment(text), ({ segment }) =>
    segment.length > KEY_TEXT ? Array.from(segment) : [segment],
  ).flat();
}

/** Encodes text that arrives without key events (paste, a phone's soft keyboard). */
export function textEvents(text: string) {
  return keyTexts(text).flatMap((ch) => [
    {
      type: 'input_keyboard' as const,
      eventType: 'keyDown' as const,
      key: ch,
      code: '',
      windowsVirtualKeyCode: 0,
      modifiers: 0,
      text: ch,
    },
    {
      type: 'input_keyboard' as const,
      eventType: 'keyUp' as const,
      key: ch,
      code: '',
      windowsVirtualKeyCode: 0,
      modifiers: 0,
    },
  ]);
}

const BUTTONS = ['left', 'middle', 'right'] as const;

export function mouseEvent(
  eventType: 'mousePressed' | 'mouseReleased' | 'mouseMoved',
  point: { x: number; y: number },
  button: number,
  mods: ModifierState,
) {
  return {
    type: 'input_mouse' as const,
    eventType,
    x: point.x,
    y: point.y,
    button: eventType === 'mouseMoved' ? 'none' : (BUTTONS[button] ?? 'left'),
    clickCount: eventType === 'mouseMoved' ? 0 : 1,
    modifiers: modifiers(mods),
  };
}

export function wheelEvent(point: { x: number; y: number }, deltaX: number, deltaY: number) {
  return {
    type: 'input_mouse' as const,
    eventType: 'mouseWheel' as const,
    x: point.x,
    y: point.y,
    deltaX,
    deltaY,
  };
}

export interface TouchPoint extends Point {
  id: number;
}

/**
 * Encodes a touch: every finger down, two at most, which is a pinch. An end or a cancel names no
 * finger and lifts them all, because Chrome refuses one that carries points
 * (https://chromedevtools.github.io/devtools-protocol/tot/Input/#method-dispatchTouchEvent).
 * `took` is how long the finger took for it, in milliseconds: the relay plays the touch at the
 * finger's pace and not the network's, which is what keeps a scroll's momentum.
 */
export function touchEvent(
  eventType: 'touchStart' | 'touchMove' | 'touchEnd' | 'touchCancel',
  points: readonly TouchPoint[],
  took: number,
) {
  const down = eventType === 'touchStart' || eventType === 'touchMove';
  return {
    type: 'input_touch' as const,
    eventType,
    touchPoints: down ? points.slice(0, 2) : [],
    took: Math.round(took),
  };
}
