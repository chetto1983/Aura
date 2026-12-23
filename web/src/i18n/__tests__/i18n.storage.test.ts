import { afterEach, describe, expect, it, vi } from 'vitest';

describe('the language where storage is refused', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.resetModules();
  });

  it('loads, changes for this tab and names it on <html>', async () => {
    for (const method of ['getItem', 'setItem'] as const) {
      vi.spyOn(Storage.prototype, method).mockImplementation(() => {
        throw new Error('denied');
      });
    }
    vi.resetModules();
    const { default: i18n, changeAppLanguage } = await import('../i18n');
    await changeAppLanguage('it');
    expect(i18n.language).toBe('it');
    expect(document.documentElement.lang).toBe('it');
    await changeAppLanguage('en');
    expect(document.documentElement.lang).toBe('en');
  });
});
