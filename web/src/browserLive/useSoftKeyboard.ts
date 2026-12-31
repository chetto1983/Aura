import {
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useRef,
  useState,
  type FocusEvent,
  type InputEvent,
  type KeyboardEvent,
  type RefObject,
} from 'react';
import { keyEvent, textEvents } from './liveInput';
import {
  bringInSight,
  fieldAt,
  FILLER,
  keyboardFor,
  typedSince,
  type FieldKind,
  type PageField,
  type PageFields,
  type PagePoint,
} from './softKeyboard';
import type { LiveEvent } from './livePosts';

/** For this long after a tap, what the page says of its focus may be about the time before it. */
const SETTLE_MS = 1500;
/** How far above the keyboard a field stands, and half of a line of text, in pixels. */
const MARGIN = 8;
const HALF_LINE = 24;
/** Past this the hidden field starts afresh, so that it never grows without end. */
const LONGEST = 256;

const BACKSPACE = {
  key: 'Backspace',
  code: 'Backspace',
  keyCode: 8,
  altKey: false,
  ctrlKey: false,
  metaKey: false,
  shiftKey: false,
};

/** What the keyboard is up for: a field the page named or, `free`, a place Aura cannot see into. */
interface Raised {
  readonly field: PageField | null;
  readonly tap: PagePoint | null;
  readonly free: boolean;
}

interface LastTap {
  readonly point: PagePoint;
  readonly at: number;
  /** The field of the page that had the focus before it. */
  readonly from: PageField | null;
}

interface Space {
  readonly width: number;
  /** The part of the page in sight: all of it, or what the keyboard leaves. */
  readonly visible: number;
  readonly height: number;
  /** The width in the page's own pixels. */
  readonly pageWidth: number;
}

/** Whether two boxes are one field, which the page may have scrolled. */
function sameField(a: PageField, b: PageField | null | undefined): boolean {
  return a.kind === b?.kind && a.x === b.x && a.width === b.width && a.height === b.height;
}

/** What the page must stand still for: the field, or where the finger was in one that is too tall. */
function stretchOf({ field, tap }: Raised, { width, visible, pageWidth }: Space) {
  const scale = width / pageWidth;
  if (field && field.height * scale + 2 * MARGIN <= visible) {
    const top = field.y * scale;
    return { top: top - MARGIN, bottom: top + field.height * scale + MARGIN };
  }
  const y = (tap ?? field)?.y;
  return y === undefined ? null : { top: y * scale - HALF_LINE, bottom: y * scale + HALF_LINE };
}

/** What a phone's keyboard calls most of its keys, and one that chooses among words any of them. */
const UNNAMED = new Set(['Unidentified', 'Process', 'Dead']);

/** A key that the hidden field turns into text, or that is a paste: `input` or `paste` tells it. */
function fieldTakes(e: KeyboardEvent): boolean {
  if (e.nativeEvent.isComposing || UNNAMED.has(e.key)) return true;
  // Ctrl and Alt together are AltGr, which writes.
  const shortcut = e.ctrlKey !== e.altKey || e.metaKey;
  if (shortcut) return (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'v';
  return e.key.length === 1 || e.key === 'Backspace';
}

/**
 * A phone's keyboard for the page of the live view (softKeyboard.ts): when it opens and closes, what
 * was typed on it, and how far the page moves up for it. `active` is while a finger drives the page.
 */
export function useSoftKeyboard({
  active,
  fields,
  space,
  stage,
  send,
}: {
  readonly active: boolean;
  readonly fields: PageFields | null;
  readonly space: Space | null;
  readonly stage: RefObject<HTMLElement | null>;
  readonly send: (event: LiveEvent) => void;
}) {
  // Two, because Chrome on Android gives a field that has ever been a password no suggestions again
  // (ImeUtils.java, HAS_BEEN_PASSWORD_FIELD).
  const text = useRef<HTMLInputElement>(null);
  const password = useRef<HTMLInputElement>(null);
  const [raised, setRaised] = useState<Raised | null>(null);
  const focused = fields?.focused ?? null;
  // It goes with the focus of the page.
  const over =
    raised && focused ? { ...raised, field: focused, free: focused.kind === 'frame' } : raised;
  const kind = useRef<FieldKind>('frame');
  const typed = useRef(FILLER);
  const sawFocus = useRef(false);
  /** Something was typed since the keyboard went up. */
  const inUse = useRef(false);
  const lastTap = useRef<LastTap | null>(null);
  const shown = space !== null && space.visible < space.height;

  const startAfresh = (input: HTMLInputElement) => {
    input.value = FILLER;
    input.setSelectionRange(FILLER.length, FILLER.length);
    typed.current = FILLER;
  };

  const raise = (next: Raised) => {
    kind.current = next.field?.kind ?? 'frame';
    const input = kind.current === 'password' ? password.current : text.current;
    if (input === null) return;
    const { inputMode, enterKeyHint } = keyboardFor(kind.current);
    input.setAttribute('inputmode', inputMode);
    input.setAttribute('enterkeyhint', enterKeyHint);
    input.disabled = false;
    startAfresh(input);
    input.focus({ preventScroll: true });
    if (raised === null) inUse.current = false;
    setRaised(next);
    sawFocus.current = false;
  };

  const lower = () => {
    if (raised !== null) stage.current?.focus({ preventScroll: true });
  };

  /** Focuses inside the tap itself, on what is already known of the page: a phone wants it so. */
  const tap = (point: PagePoint) => {
    lastTap.current = { point, at: performance.now(), from: focused };
    const field = fields && fieldAt(fields, point);
    if (field) {
      // The focus is there with no keyboard in sight: only a new one asks for it again.
      if (!shown) lower();
      raise({ field, tap: point, free: false });
      sawFocus.current = field === focused;
    } else if (over?.free) setRaised({ ...over, tap: point });
    else lower();
  };

  const toggle = () => {
    if (raised) lower();
    else raise({ field: focused, tap: lastTap.current?.point ?? null, free: true });
  };

  const hear = useEffectEvent(() => {
    const last = lastTap.current;
    const tapped = last !== null && performance.now() - last.at < SETTLE_MS ? last : null;
    if (raised === null) {
      // The tap opened a field that nobody could know of, as a search box is. Chrome on Android
      // still opens the keyboard now; elsewhere the next tap on the field does.
      const moved = focused !== null && tapped !== null && !sameField(focused, tapped.from);
      if (active && moved && focused.kind !== 'frame')
        raise({ field: focused, tap: tapped.point, free: false });
    } else if (focused) {
      const old = !sawFocus.current && sameField(focused, tapped?.from);
      if (old) return;
      if (focused.kind !== kind.current) raise({ ...raised, field: focused });
      sawFocus.current = true;
    } else if (fields && !raised.free && (sawFocus.current || tapped === null)) lower();
  });
  useEffect(() => {
    hear();
  }, [fields]);
  useEffect(() => {
    if (raised === null) return undefined;
    // A page whose focus the tap did not change says nothing more. One that has not answered yet is no
    // reason to close the keyboard under the fingers of somebody who types.
    const settled = setTimeout(() => {
      if (!inUse.current) hear();
    }, SETTLE_MS);
    return () => {
      clearTimeout(settled);
    };
  }, [raised]);

  const putAway = useEffectEvent(lower);
  useLayoutEffect(() => {
    if (!active) putAway();
  }, [active]);
  useLayoutEffect(() => {
    // The phone has a key of its own that puts the keyboard away and leaves the focus.
    if (!shown) putAway();
  }, [shown]);

  const [shift, setShift] = useState(0);
  const stretch = over && space && stretchOf(over, space);
  const needed = stretch ? bringInSight(shift, stretch, space.visible, space.height) : 0;
  if (needed !== shift) setShift(needed);
  // In sight over what is typed in, or the browser would scroll the view itself to show it.
  const line = stretch ? (stretch.top + stretch.bottom) / 2 : 0;
  const top = space ? Math.min(Math.max(line, needed), needed + space.visible - 1) : 0;

  const onKey = (eventType: 'keyDown' | 'keyUp') => (e: KeyboardEvent<HTMLInputElement>) => {
    e.stopPropagation();
    inUse.current = true;
    if (fieldTakes(e)) return;
    e.preventDefault();
    send(keyEvent(e, eventType));
    startAfresh(e.currentTarget);
  };
  const events = {
    onKeyDown: onKey('keyDown'),
    onKeyUp: onKey('keyUp'),
    onInput: (e: InputEvent<HTMLInputElement>) => {
      const input = e.currentTarget;
      inUse.current = true;
      const { deleted, inserted } = typedSince(typed.current, input.value);
      for (let i = 0; i < deleted; i += 1) {
        send(keyEvent(BACKSPACE, 'keyDown'));
        send(keyEvent(BACKSPACE, 'keyUp'));
      }
      for (const event of textEvents(inserted)) send(event);
      typed.current = input.value;
      const long = input.value.length > LONGEST && !e.nativeEvent.isComposing;
      if (input === password.current || long || !input.value.startsWith(FILLER)) startAfresh(input);
    },
    onBlur: (e: FocusEvent<HTMLInputElement>) => {
      e.currentTarget.value = '';
      e.currentTarget.disabled = true;
      setRaised(null);
    },
  };

  return {
    fields: { text, password, events, top },
    up: raised !== null,
    /** There is nothing to tap: the keyboard comes from a button. */
    button: active && (!fields || focused?.kind === 'frame' || raised?.free === true),
    shift,
    tap,
    toggle,
  };
}
