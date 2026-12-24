import type { OpenPlace } from './usePins';

/** The box as it opens, one line written. It grows down, and the frame clips nothing it needs. */
export const CARD = { width: 300, height: 104 } as const;
const GAP = 8;

const within = (value: number, room: number) => Math.min(Math.max(GAP, value), Math.max(GAP, room));

/** Where the open pin's box goes over the frame: under what it points at, over it when there is no
 *  room under, and always inside, whatever the page says. */
export function placeCard({ rect, frame }: OpenPlace) {
  const width = Math.min(CARD.width, frame.width - GAP * 2);
  const lowest = frame.height - CARD.height - GAP;
  const under = rect.y + rect.height + GAP;
  const over = rect.y - CARD.height - GAP;
  const top = under <= lowest ? under : over >= GAP ? over : lowest;
  return {
    left: within(rect.x, frame.width - width - GAP),
    top: within(top, lowest),
    width,
  };
}
