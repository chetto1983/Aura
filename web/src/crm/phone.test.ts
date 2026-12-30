import { afterEach, describe, expect, it } from 'vitest';
import { browserRegion, e164Phone, readablePhones, shownPhone } from './phone';
import { draftOf, entryFor, tidyDraft } from './phoneEntry';
import i18n from '@/i18n/i18n';

describe('a phone number', () => {
  it('is written in E.164, a local one read in the given country', () => {
    expect(e164Phone('0141 123456', 'IT')).toBe('+390141123456');
    expect(e164Phone('339 744 0232', 'IT')).toBe('+393397440232');
    expect(e164Phone('0331 1234567', 'IT')).toBe('+3903311234567');
    expect(e164Phone('+41 44 668 18 00', 'IT')).toBe('+41446681800');
    expect(e164Phone('+393397440232', undefined)).toBe('+393397440232');
    expect(e164Phone('+39 0141 123456 ext. 12', 'IT')).toBe('+390141123456;ext=12');
  });

  it('is refused when it is not a number', () => {
    expect(e164Phone('12', 'IT')).toBeNull();
    expect(e164Phone('non ce l’ho', 'IT')).toBeNull();
    expect(e164Phone('+39 1', 'IT')).toBeNull();
  });

  // The library would pick the number out of the text and the rest would be gone on save.
  it('is refused with words beside it, its extension aside', () => {
    expect(e164Phone('324 868 2055 ufficio', 'IT')).toBeNull();
    expect(e164Phone('tel 324 868 2055', 'IT')).toBeNull();
    expect(e164Phone('02 7654321 int. 12 ufficio', 'IT')).toBeNull();
    expect(e164Phone('+39 324 868 2055 ufficio')).toBeNull();
    expect(e164Phone(' 02 7654321 int. 12 ', 'IT')).toBe('+39027654321;ext=12');
    expect(e164Phone('(213) 373-4253', 'US')).toBe('+12133734253');
  });

  it('is shown with its country code', () => {
    expect(shownPhone('0141123456', 'IT')).toBe('+39 0141 123456');
    expect(shownPhone('abc', 'IT')).toBeNull();
  });

  it('reads a stored list of numbers, and leaves any other text alone', () => {
    expect(readablePhones('+393397440232, +4989123456')).toBe('+39 339 744 0232, +49 89 123456');
    expect(readablePhones('0141 123456')).toBe('0141 123456');
    expect(readablePhones('+1 nope')).toBe('+1 nope');
    expect(readablePhones('—')).toBe('—');
  });

  it("reads the browser's country off its language", () => {
    expect(browserRegion('it-IT')).toBe('IT');
    expect(browserRegion('it')).toBe('IT');
    expect(browserRegion('de-CH')).toBe('CH');
    expect(browserRegion('es-419')).toBeUndefined();
  });
});

describe('an extension', () => {
  afterEach(() => i18n.changeLanguage('en'));

  it.each([
    ['it', 'int.'],
    ['en', 'ext.'],
  ])('reads in %s as "%s", and what is read is stored as before', async (language, word) => {
    await i18n.changeLanguage(language);
    for (const [stored, shown, box] of [
      ['+39027654321;ext=12', `+39 02 765 4321 ${word} 12`, `02 765 4321 ${word} 12`],
      ['+12133734253;ext=7', `+1 213 373 4253 ${word} 7`, `(213) 373-4253 ${word} 7`],
      // No country (+800): the box holds the whole international form.
      ['+80012345678;ext=5', `+800 1234 5678 ${word} 5`, `+800 1234 5678 ${word} 5`],
    ] as const) {
      expect(shownPhone(stored)).toBe(shown);
      expect(readablePhones(`${stored}, +4989123456`)).toBe(`${shown}, +49 89 123456`);
      expect(e164Phone(shown)).toBe(stored);
      const draft = draftOf(stored, 'IT');
      expect(draft.text).toBe(box);
      expect(entryFor(draft)).toBe(stored);
      expect(tidyDraft(draft, stored).text).toBe(box);
    }
  });
});
