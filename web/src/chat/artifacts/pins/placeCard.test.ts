import { describe, expect, it } from 'vitest';
import { CARD, placeCard } from './placeCard';

const frame = { width: 800, height: 600 };
const at = (x: number, y: number, width = 100, height = 20) => ({
  n: 1,
  rect: { x, y, width, height },
  frame,
});

describe('placeCard', () => {
  it('goes under the part, at its left edge', () => {
    expect(placeCard(at(40, 50))).toEqual({ left: 40, top: 78, width: CARD.width });
  });

  it('goes over a part near the bottom', () => {
    expect(placeCard(at(40, 560)).top).toBe(560 - CARD.height - 8);
  });

  it('stays in the frame for a part as tall as it', () => {
    const { top } = placeCard(at(0, 0, 800, 600));
    expect(top).toBe(600 - CARD.height - 8);
  });

  it.each([
    at(-5000, -5000),
    at(9000, 9000),
    at(1e12, 1e12, 1e12, 1e12),
    { ...at(700, 10), frame: { width: 320, height: 90 } },
  ])('never leaves the frame', (place) => {
    const { left, top, width } = placeCard(place);
    expect(left).toBeGreaterThanOrEqual(8);
    expect(top).toBeGreaterThanOrEqual(8);
    expect(left + width).toBeLessThanOrEqual(place.frame.width);
  });
});
