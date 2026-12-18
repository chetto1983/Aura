// The postMessage protocol between the side panel and the picker the render route injects into
// an artifact under ?annotate=1 (internal/agui/artifact_picker.js). The frame's origin is
// "null", so the panel trusts a message only for coming from its own frame's contentWindow
// (usePins); what the frame sends is capped here, never filtered: the operator reads every
// pin before it reaches the agent.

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

function fromPicker(data: unknown, type: 'pick' | 'end'): Fields | null {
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
  return typeof value === 'string' && value !== '' ? { [key]: value.slice(0, PIN_CAPS[key]) } : {};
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

/** The picker's Escape: comment mode ended inside the frame. */
export const isPickerEnd = (data: unknown): boolean => fromPicker(data, 'end') !== null;

export const modeMessage = (on: boolean) => ({ source: SOURCE, type: 'mode', on });

/** What the frame needs to draw the markers: never the notes. */
export function pinsMessage(pins: readonly (PinPick & { readonly n: number })[]) {
  return {
    source: SOURCE,
    type: 'pins',
    pins: pins.map(({ n, selector, rect }) =>
      selector === undefined ? { n, rect } : { n, selector, rect },
    ),
  };
}
