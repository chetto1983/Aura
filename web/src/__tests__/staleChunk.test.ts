import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { isStaleChunkError, reloadOnce } from '../staleChunk';

describe('isStaleChunkError', () => {
  it.each([
    'Failed to fetch dynamically imported module: http://aura.test/assets/GraphExplorer-B-vR-z-8.js',
    'Importing a module script failed.',
    'error loading dynamically imported module: http://aura.test/assets/a.js',
    'Unable to preload CSS for /assets/BoardWorkspace-DpoMhEca.css',
    "'text/html' is not a valid JavaScript MIME type.",
  ])('knows %s, in any letter case', (message) => {
    expect(isStaleChunkError(new TypeError(message))).toBe(true);
    expect(isStaleChunkError(new Error(message.toUpperCase()))).toBe(true);
  });

  it.each([
    new TypeError('x is not a function'),
    null,
    undefined,
    'Failed to fetch dynamically imported module: /assets/a.js',
    { message: 'Importing a module script failed.' },
  ])('leaves %o alone', (error) => {
    expect(isStaleChunkError(error)).toBe(false);
  });
});

describe('reloadOnce', () => {
  const reload = vi.fn();

  beforeEach(() => {
    reload.mockReset();
    vi.stubGlobal('location', { reload });
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('reloads once a minute at most', () => {
    expect(reloadOnce(1000)).toBe(true);
    expect(reload).toHaveBeenCalledTimes(1);
    expect(reloadOnce(60_999)).toBe(false);
    expect(reload).toHaveBeenCalledTimes(1);
    expect(reloadOnce(61_001)).toBe(true);
    expect(reload).toHaveBeenCalledTimes(2);
    expect(sessionStorage.getItem('aura.staleChunk.reloadedAt')).toBe('61001');
  });

  // Without a stored stamp nothing would stop the next page from reloading again.
  it.each(['setItem', 'getItem'] as const)('never reloads when %s throws', (method) => {
    vi.spyOn(Storage.prototype, method).mockImplementation(() => {
      throw new Error('storage refused');
    });
    expect(reloadOnce(1000)).toBe(false);
    expect(reload).not.toHaveBeenCalled();
  });
});
