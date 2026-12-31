// A phone's keyboard on the live view of a browser (prd.md §12), without the DOM. A phone opens its
// keyboard only for a real field, so a hidden one takes the focus in the tap itself: the relay says
// beforehand where the page's fields are (docker/aura-sandbox/browser-relay.mjs, `fields`), and what
// was typed is worked out from the hidden field's value before and after.

const KINDS = [
  'text',
  'password',
  'email',
  'url',
  'tel',
  'search',
  'number',
  'multiline',
  'frame',
] as const;

/** `frame` is where Aura cannot see: another site's frame, which may hold a captcha or a field. */
export type FieldKind = (typeof KINDS)[number];

/** A box on the page, in its CSS pixels. */
interface PageBox {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

export interface PageField extends PageBox {
  readonly kind: FieldKind;
}

export interface PageFields {
  readonly focused: PageField | null;
  readonly editable: readonly PageField[];
}

export interface PagePoint {
  readonly x: number;
  readonly y: number;
}

function readField(value: unknown): PageField | null {
  if (typeof value !== 'object' || value === null) return null;
  const { x, y, width, height, kind } = value as Record<keyof PageField, unknown>;
  const sides = [x, y, width, height];
  if (!sides.every((side) => typeof side === 'number' && Number.isFinite(side))) return null;
  const box = { x, y, width, height } as PageBox;
  if (box.width <= 0 || box.height <= 0) return null;
  return { ...box, kind: KINDS.find((known) => known === kind) ?? 'text' };
}

/** The relay's `fields` message; null when it is not one, or says that the page cannot be read. */
export function readFields(message: unknown): PageFields | null {
  if (typeof message !== 'object' || message === null) return null;
  const said = message as Record<string, unknown>;
  if (said.type !== 'fields' || !Array.isArray(said.editable)) return null;
  const focused = said.focused === null ? null : readField(said.focused);
  if (focused === null && said.focused !== null) return null;
  const editable = said.editable.map(readField);
  return editable.every((field) => field !== null) ? { focused, editable } : null;
}

/** How far outside a field a fingertip still counts as on it. */
const SLOP = 6;

function covers(box: PageBox, { x, y }: PagePoint, slop: number): boolean {
  return (
    x >= box.x - slop &&
    x <= box.x + box.width + slop &&
    y >= box.y - slop &&
    y <= box.y + box.height + slop
  );
}

/** The field a finger lands on. Never a frame: a keyboard over a captcha would hide it. */
export function fieldAt({ focused, editable }: PageFields, point: PagePoint): PageField | null {
  const fields = focused && focused.kind !== 'frame' ? [focused, ...editable] : editable;
  return (
    fields.find((field) => covers(field, point, 0)) ??
    fields.find((field) => covers(field, point, SLOP)) ??
    null
  );
}

/**
 * What the hidden field holds before anything is typed: something for Backspace to delete, since a
 * phone's keyboard says nothing about a deletion in an empty field. It is made of short words, for a
 * held Backspace that comes to delete word by word. No password begins with a space, as it does, and
 * it ends with one because Gboard, tried on a phone on 2026-12-31, suggests nothing for a word that
 * begins right after another sign.
 */
export const FILLER = ` ${'_ '.repeat(16)}`;

const graphemes = new Intl.Segmenter(undefined, { granularity: 'grapheme' });
const EMOJI = /\p{Extended_Pictographic}|\p{Regional_Indicator}|\u20E3/u;

/** The text as Chrome's Backspace takes it away: an emoji whole, anything else a code point. */
function backspaceSteps(text: string): string[] {
  return Array.from(graphemes.segment(text), ({ segment }) =>
    EMOJI.test(segment) ? [segment] : Array.from(segment),
  ).flat();
}

/**
 * What the page must receive for the hidden field to have gone from `before` to `after`: that many
 * Backspaces, then the text. A value without the filler's beginning was put in whole by the phone,
 * not typed: it takes the place of what was typed, and the page never had the filler.
 */
export function typedSince(before: string, after: string): { deleted: number; inserted: string } {
  const whole = after !== '' && !after.startsWith(FILLER.charAt(0));
  const was = whole ? before.slice(FILLER.length) : before;
  let same = 0;
  while (!whole && same < was.length && was[same] === after[same]) same += 1;
  let kept = was.length;
  let deleted = 0;
  for (const step of backspaceSteps(was).reverse()) {
    if (kept <= same) break;
    kept -= step.length;
    deleted += 1;
  }
  return { deleted, inserted: after.slice(kept) };
}

/**
 * The keyboard for a kind of field, and the word on its Enter, which reaches the page as Enter. ''
 * is the keyboard of the hidden field's own type: in Chrome on Android a `text` or `search` mode
 * makes the field a multi-line one (ImeUtils.java, computeEditorInfo).
 */
export function keyboardFor(kind: FieldKind): {
  inputMode: '' | 'email' | 'url' | 'tel' | 'decimal';
  enterKeyHint: 'go' | 'search' | 'enter';
} {
  switch (kind) {
    case 'email':
    case 'url':
    case 'tel':
      return { inputMode: kind, enterKeyHint: 'go' };
    case 'number':
      return { inputMode: 'decimal', enterKeyHint: 'go' };
    case 'search':
      return { inputMode: '', enterKeyHint: 'search' };
    case 'multiline':
    case 'frame':
      return { inputMode: '', enterKeyHint: 'enter' };
    case 'text':
    case 'password':
      return { inputMode: '', enterKeyHint: 'go' };
  }
}

/**
 * How far up a page `height` tall stands for a stretch of it to be seen in the `visible` part: from
 * where it stands now, no further than the stretch needs. With the whole page in sight, not at all.
 */
export function bringInSight(
  shift: number,
  stretch: { readonly top: number; readonly bottom: number },
  visible: number,
  height: number,
): number {
  const needed = Math.min(Math.max(shift, stretch.bottom - visible), stretch.top);
  return Math.max(0, Math.min(needed, height - visible));
}
