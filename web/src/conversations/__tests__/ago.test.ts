import { describe, expect, it } from 'vitest';
import { ago } from '../ago';

const NOW = Date.parse('2026-12-27T17:00:00Z');
const said = (at: string, language = 'en') => ago(at, language, 'now', NOW);

describe('ago', () => {
  it.each([
    ['2026-12-27T16:59:30Z', 'now'],
    ['2026-12-27T17:00:30Z', 'now'],
    ['2026-12-27T16:55:00Z', '5 min'],
    ['2026-12-27T15:30:00Z', '1h'],
    ['2026-12-24T17:00:00Z', 'Thu'],
    ['2026-12-01T12:00:00Z', 'Dec 1'],
    ['not a time', ''],
    ['', ''],
  ])('%s reads %s', (at, want) => {
    expect(said(at)).toBe(want);
  });

  it('names the day in the reader’s language', () => {
    expect(said('2026-12-24T17:00:00Z', 'it')).toBe('gio');
  });
});
