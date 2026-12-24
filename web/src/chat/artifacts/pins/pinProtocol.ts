// The postMessage protocol between the side panel and the picker the render route injects into
// an artifact under ?annotate=1 (internal/agui/artifact_picker.js). The frame's origin is
// "null", so the panel trusts a message only for coming from its own frame's contentWindow
// (usePins). What the frame sends is capped here and kept on one line, never filtered: the agent
// gets the page's own words back, and no page can write a line of its own, such as a note.

const SOURCE = 'aura-annotate';

export const PIN_CAPS = { selector: 180, text: 80, tag: 32, note: 2000, pins: 20 } as const;

export interface PinRect {
  readonly x: number;
  readonly y: number;
  readonly width: number;
  readonly height: number;
}

export interface PinPick {
  readonly kind: 'element' | 'area';
  readonly selector?: string;
  readonly tag?: string;
  readonly text?: string;
  readonly rect: PinRect;
}

export interface Pin extends PinPick {
  readonly n: number;
  readonly note: string;
}

type Fields = Readonly<Record<string, unknown>>;

function fromPicker(data: unknown, type: 'pick' | 'end' | 'at' | 'open'): Fields | null {
  if (typeof data !== 'object' || data === null) return null;
  const fields = data as Fields;
  return fields.source === SOURCE && fields.type === type ? fields : null;
}

const finite = (value: unknown): value is number =>
  typeof value === 'number' && Number.isFinite(value);

function parseRect(value: unknown): PinRect | null {
  if (typeof value !== 'object' || value === null) return null;
  const { x, y, width, height } = value as Fields;
  if (!finite(x) || !finite(y) || !finite(width) || !finite(height)) return null;
  return width < 0 || height < 0 ? null : { x, y, width, height };
}

type Capped = 'selector' | 'tag' | 'text';

function capped(fields: Fields, key: Capped): Pick<PinPick, Capped> {
  const value = fields[key];
  if (typeof value !== 'string') return {};
  const line = value.replace(/\s+/g, ' ').trim();
  return line === '' ? {} : { [key]: line.slice(0, PIN_CAPS[key]) };
}

/** A pick from the picker, every string capped, or null for anything not in the pick shape. */
export function parsePick(data: unknown): PinPick | null {
  const fields = fromPicker(data, 'pick');
  if (fields === null) return null;
  const { kind } = fields;
  if (kind !== 'element' && kind !== 'area') return null;
  const rect = parseRect(fields.rect);
  if (rect === null) return null;
  if (kind === 'area') return { kind, rect };
  return {
    kind,
    rect,
    ...capped(fields, 'selector'),
    ...capped(fields, 'tag'),
    ...capped(fields, 'text'),
  };
}

/** Where a pin is in the frame, not in its page. */
export interface PinPlace {
  readonly n: number;
  readonly rect: PinRect;
}

export function parsePlace(data: unknown): PinPlace | null {
  const fields = fromPicker(data, 'at');
  const rect = parseRect(fields?.rect);
  return rect === null || !finite(fields?.n) ? null : { n: fields.n, rect };
}

/** The number of the marker the person pressed. */
export function parseOpen(data: unknown): number | null {
  const n = fromPicker(data, 'open')?.n;
  return finite(n) ? n : null;
}

/** Escape pressed inside the frame. */
export const isPickerEnd = (data: unknown): boolean => fromPicker(data, 'end') !== null;

export const modeMessage = (on: boolean) => ({ source: SOURCE, type: 'mode', on });

/** What the frame needs to draw the markers: never the notes. It answers with the place of the
 *  pin whose box is open. */
export function pinsMessage(
  pins: readonly (PinPick & { readonly n: number })[],
  active: number | null,
) {
  return {
    source: SOURCE,
    type: 'pins',
    pins: pins.map(({ n, selector, rect }) =>
      selector === undefined ? { n, rect } : { n, selector, rect },
    ),
    active,
  };
}
