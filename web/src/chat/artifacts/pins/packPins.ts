import type { Pin } from './pinProtocol';

interface PackInput {
  readonly fileName: string;
  /** 1-based; null for an artifact with a single version. */
  readonly version: { readonly index: number; readonly count: number } | null;
  /** Where the box delivered the file: what the agent rebuilds and sends again. */
  readonly boxPath: string | null;
  readonly pins: readonly Pin[];
  /** The change asked for the whole page. */
  readonly page: string;
}

/** An element pin's target, `<tag> "text"`, as the agent reads it. */
function elementTarget(pin: Pin): string {
  return [
    pin.tag === undefined ? '' : `<${pin.tag}>`,
    pin.text === undefined ? '' : `"${pin.text}"`,
  ]
    .filter((part) => part !== '')
    .join(' ');
}

const px = (value: number) => String(Math.round(value));

// The labels are English like every prompt Aura gives a model; the operator's note goes in as typed.
function targetOf(pin: Pin): string {
  if (pin.kind === 'area') {
    return `area on the page (${px(pin.rect.width)}×${px(pin.rect.height)}px)`;
  }
  return elementTarget(pin);
}

// The picker sends no selector for an element no short path tells apart (a mark deep in one of
// several identical cards): its place on the page is then what names it.
function locatorOf(pin: Pin): string | null {
  if (pin.selector !== undefined) return `Selector: ${pin.selector}`;
  if (pin.kind === 'area') return null;
  const { x, y, width, height } = pin.rect;
  return `Position: x=${px(x)}, y=${px(y)}, ${px(width)}×${px(height)} px from the page's top-left`;
}

function packPin(pin: Pin): string {
  const target = targetOf(pin);
  return [
    `Comment ${String(pin.n)}`,
    target === '' ? null : `Target: ${target}`,
    locatorOf(pin),
    pin.note.trim() === '' ? null : `Note: ${pin.note}`,
  ]
    .filter((line) => line !== null)
    .join('\n');
}

/** The changes as the text the agent reads. The chat shows them in a person's words, read back by
 *  readPageChanges: the two change together. */
export function packPins({ fileName, version, boxPath, pins, page }: PackInput): string {
  const where =
    version === null ? '' : `, version ${String(version.index)} of ${String(version.count)}`;
  const head = [
    `Pinned comments on ${fileName}${where}.`,
    boxPath === null
      ? null
      : `Delivered file: ${boxPath}. Change its source, rebuild, and send_file the same path.`,
  ]
    .filter((line) => line !== null)
    .join('\n');
  const whole = page.trim() === '' ? [] : [`Comment on the whole page\nNote: ${page}`];
  return [head, ...whole, ...pins.map(packPin)].join('\n\n');
}
