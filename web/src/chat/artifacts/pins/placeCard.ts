import type { CSSProperties } from 'react';
import type { OpenPlace } from './usePins';

/** The box, as tall as its field lets it grow. */
export const CARD = { width: 300, tallest: 176 } as const;
const GAP = 8;

const atLeastGap = (value: number) => Math.max(GAP, value);

/** Where the open pin's box goes over the frame, whatever the page says: under what it points at;
 *  with no room there, over it; else at the frame's end. In the last two it grows up, so that a
 *  long note never takes the arrow out of the frame. */
export function placeCard({ rect, frame }: OpenPlace): CSSProperties {
  const width = Math.min(CARD.width, frame.width - GAP * 2);
  const left = atLeastGap(Math.min(rect.x, frame.width - width - GAP));
  const under = atLeastGap(rect.y + rect.height + GAP);
  if (under + CARD.tallest + GAP <= frame.height) return { left, width, top: under };
  const fitsOver = rect.y >= CARD.tallest + GAP * 2;
  return { left, width, bottom: fitsOver ? atLeastGap(frame.height - rect.y + GAP) : GAP };
}
