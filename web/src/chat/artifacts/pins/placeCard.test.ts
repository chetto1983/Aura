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

  it('goes over a part near the bottom, and grows up from there', () => {
    expect(placeCard(at(40, 560))).toEqual({ left: 40, bottom: 48, width: CARD.width });
  });

  it('goes to the frame’s end for a part with no room under or over it', () => {
    expect(placeCard(at(0, 0, 800, 600))).toEqual({ left: 8, bottom: 8, width: CARD.width });
    expect(placeCard(at(0, 100, 800, 350))).toEqual({ left: 8, bottom: 8, width: CARD.width });
  });

  it('has room under for the longest note, or does not go there', () => {
    const last = 600 - 20 - 8 - CARD.tallest - 8;
    expect(placeCard(at(40, last)).top).toBe(last + 28);
    expect(placeCard(at(40, last + 1)).top).toBeUndefined();
  });

  it.each([
    at(-5000, -5000),
    at(9000, 9000),
    at(1e12, 1e12, 1e12, 1e12),
    { ...at(700, 10), frame: { width: 320, height: 90 } },
  ])('never leaves the frame', (place) => {
    const { left, top, bottom, width } = placeCard(place);
    expect(left).toBeGreaterThanOrEqual(8);
    expect(top ?? bottom).toBeGreaterThanOrEqual(8);
    expect(Number(top ?? bottom)).toBeLessThanOrEqual(Math.max(8, place.frame.height - 8));
    expect(Number(left) + Number(width)).toBeLessThanOrEqual(place.frame.width);
  });
});
