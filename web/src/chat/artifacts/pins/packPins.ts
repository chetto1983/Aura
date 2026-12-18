import type { Pin } from './pinProtocol';

interface PackInput {
  readonly fileName: string;
  /** 1-based; null for an artifact with a single version. */
  readonly version: { readonly index: number; readonly count: number } | null;
  /** Where the box delivered the file: what the agent rebuilds and sends again. */
  readonly boxPath: string | null;
  readonly pins: readonly Pin[];
}

/** An element pin's target, `<tag> "text"`, as the pin list shows it and the agent reads it. */
export function elementTarget(pin: Pin): string {
  return [
    pin.tag === undefined ? '' : `<${pin.tag}>`,
    pin.text === undefined ? '' : `"${pin.text}"`,
  ]
    .filter((part) => part !== '')
    .join(' ');
}

// The labels are English like every prompt Aura gives a model; the operator's note goes in as typed.
function targetOf(pin: Pin): string {
  if (pin.kind === 'area') {
    return `area on the page (${String(Math.round(pin.rect.width))}×${String(Math.round(pin.rect.height))}px)`;
  }
  return elementTarget(pin);
}

function packPin(pin: Pin): string {
  const target = targetOf(pin);
  return [
    `Comment ${String(pin.n)}`,
    target === '' ? null : `Target: ${target}`,
    pin.selector === undefined ? null : `Selector: ${pin.selector}`,
    pin.note.trim() === '' ? null : `Note: ${pin.note}`,
  ]
    .filter((line) => line !== null)
    .join('\n');
}

/** The pins as the text the operator reads in the composer and sends to the agent. */
export function packPins({ fileName, version, boxPath, pins }: PackInput): string {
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
  return [head, ...pins.map(packPin)].join('\n\n');
}
