import { expect, it } from 'vitest';
import { isDay, shortDay } from './day';

it('takes as a day only what a calendar holds', () => {
  expect(isDay('2026-03-31')).toBe(true);
  for (const key of ['', '31/03/2026', '2026-13-01', 'new:2026-03-31', '2026-03']) {
    expect(isDay(key)).toBe(false);
  }
});

it('says the year only when it is not that of the day beside it', () => {
  expect(shortDay('2026-03-04', 'it', '2026-03-31')).toBe('4 mar');
  expect(shortDay('2025-04-28', 'it', '2026-03-31')).toBe('28 apr 2025');
  expect(shortDay('2026-03-04', 'it', '')).toBe('4 mar 2026');
  expect(shortDay('2026-03-04', 'en', '2026-03-31')).toBe('Mar 4');
});
