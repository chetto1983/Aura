import { afterEach, describe, expect, it, vi } from 'vitest';
import { getCountries, getExampleNumber } from 'libphonenumber-js/max';
import examples from 'libphonenumber-js/mobile/examples';
import * as flags from 'country-flag-icons/react/3x2';
import { e164Phone, isTwoPhones, shownPhone } from './phone';
import {
  chooseCountry,
  countryList,
  defaultCountry,
  draftOf,
  entryFor,
  rememberCountry,
  searchCountries,
  tidyDraft,
  typedDraft,
  type PhoneDraft,
} from './phoneEntry';
import { ACCEPTED, REFUSED, TWO_NUMBERS, VOICEMAIL_DIGITS } from '@/test/phoneRows';

afterEach(() => {
  localStorage.clear();
  vi.restoreAllMocks();
});

/** Keys as a person presses them: each one at the end of what the box holds by then. */
function keys(start: PhoneDraft, typed: string): PhoneDraft {
  let draft = start;
  for (const key of typed) {
    const next = draft.text + key;
    draft = typedDraft(draft, next, next.length, 'IT');
  }
  return draft;
}

const IT: PhoneDraft = { country: 'IT', text: '' };

describe('the country an empty box starts from', () => {
  it("is the last one chosen here, else the browser language's, else Italy", () => {
    const language = vi.spyOn(navigator, 'language', 'get').mockReturnValue('en-US');
    expect(defaultCountry()).toBe('US');
    language.mockReturnValue('es-419');
    expect(defaultCountry()).toBe('IT');
    rememberCountry('CH');
    expect(defaultCountry()).toBe('CH');
    localStorage.setItem('aura.crm.phone-country', 'nowhere');
    expect(defaultCountry()).toBe('IT');
  });

  it('survives a browser with no storage', () => {
    vi.spyOn(navigator, 'language', 'get').mockReturnValue('de-CH');
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied');
    });
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied');
    });
    expect(() => {
      rememberCountry('FR');
    }).not.toThrow();
    expect(defaultCountry()).toBe('CH');
  });
});

describe('a stored number', () => {
  it.each([
    ['+39 324 868 2055', 'IT', '324 868 2055'],
    ['+39 02 765 4321 ext. 12', 'IT', '02 765 4321 ext. 12'],
    ['+41 44 668 18 00', 'CH', '44 668 18 00'],
    ['+1 213 373 4253', 'US', '(213) 373-4253'],
    ['+800 1234 5678', undefined, '+800 1234 5678'],
  ])('%s opens in its country', (stored, country, text) => {
    expect(draftOf(stored, 'IT')).toEqual({ country, text });
  });

  it('that is not valid is shown under its code, or whole, and never rewritten', () => {
    expect(draftOf('+39 12', 'CH')).toEqual({ country: 'IT', text: '12' });
    // With no code a stored value is Italian (W61), wherever the device last chose.
    expect(draftOf('339 12', 'CH')).toEqual({ country: 'IT', text: '339 12' });
    expect(draftOf('0141 123456', 'US')).toEqual({ country: 'IT', text: '0141 123456' });
    expect(draftOf('+999 1', 'IT')).toEqual({ country: undefined, text: '+999 1' });
    expect(draftOf('', 'CH')).toEqual({ country: 'CH', text: '' });
  });

  // Every country's own example: what the box shows reads back to the number stored.
  it('reads back the same from what the box shows, in every country', () => {
    const lost = getCountries().filter((country) => {
      const number = getExampleNumber(country, examples);
      if (number === undefined) return false;
      const draft = draftOf(number.formatInternational(), 'IT');
      return entryFor(draft) !== number.number;
    });
    expect(lost).toEqual([]);
  });
});

describe('what is written for a box', () => {
  it('is E.164, or the code and the text as typed, which the form refuses', () => {
    expect(entryFor({ country: 'IT', text: '324 868 2055' })).toBe('+393248682055');
    expect(entryFor({ country: 'IT', text: '02 7654321 int. 12' })).toBe('+39027654321;ext=12');
    expect(entryFor({ country: 'IT', text: '+39 324 868 2055' })).toBe('+393248682055');
    expect(entryFor({ country: 'IT', text: '0039 324 868 2055' })).toBe('+393248682055');
    expect(entryFor({ country: 'US', text: '0041 44 668 18 00' })).toBe('+41446681800');
    expect(entryFor({ country: 'IT', text: '12' })).toBe('+39 12');
    expect(entryFor({ country: 'US', text: 'chiamare dopo' })).toBe('+1 chiamare dopo');
    expect(entryFor({ country: undefined, text: '+4' })).toBe('+4');
    expect(entryFor({ country: 'IT', text: '  ' })).toBe('');
  });

  // A voicemail is a number where it is chosen; only Italy's data is not trusted without a code.
  it('carries the code of any other country, a voicemail included', () => {
    expect(entryFor({ country: 'CH', text: '860123456789' })).toBe('+41860123456789');
    expect(entryFor({ country: 'IT', text: '33 1 42 68 53 00' })).toBe('33 1 42 68 53 00');
  });

  // crmForm.ts reads each entry again with the browser's country: it has to agree with the box.
  it('is refused by the form exactly when it is not valid for its country', () => {
    for (const language of ['it-IT', 'en-US', 'de-CH']) {
      vi.spyOn(navigator, 'language', 'get').mockReturnValue(language);
      for (const country of ['IT', 'US', 'CH', 'GB'] as const) {
        const example = getExampleNumber(country, examples)?.formatNational() ?? '';
        for (let length = 1; length <= example.length; length += 1) {
          const entry = entryFor({ country, text: example.slice(0, length) });
          const reread = e164Phone(entry);
          expect(reread === null || reread === entry, `${country} ${entry}`).toBe(true);
        }
      }
    }
  });
});

describe('typing', () => {
  it('spaces the number as its country writes it, as the digits arrive', () => {
    expect(keys(IT, '3248').text).toBe('324 8');
    expect(keys(IT, '3248682055').text).toBe('324 868 2055');
    expect(keys({ country: 'US', text: '' }, '2133734253').text).toBe('(213) 373-4253');
    // Without the trunk zero the visible prefix makes people leave out.
    expect(keys({ country: 'CH', text: '' }, '446681800').text).toBe('44 668 18 00');
  });

  it('leaves a deletion as the person made it, a space or a bracket included', () => {
    const spaced = keys(IT, '3248682');
    expect(spaced.text).toBe('324 868 2');
    expect(typedDraft(spaced, '324 8682', 7, 'IT')).toEqual({
      country: 'IT',
      text: '324 8682',
      caret: 7,
    });
    const bracket: PhoneDraft = { country: 'US', text: '(213)' };
    expect(typedDraft(bracket, '(213', 4, 'IT').text).toBe('(213');
  });

  it('leaves an edit in the middle where it is, caret included', () => {
    const draft = keys(IT, '3248682055');
    expect(typedDraft(draft, '3249 868 2055', 4, 'IT')).toEqual({
      country: 'IT',
      text: '3249 868 2055',
      caret: 4,
    });
  });

  it('leaves a pasted number as written', () => {
    expect(typedDraft(IT, '044 668 18 00', 13, 'IT').text).toBe('044 668 18 00');
  });

  it('leaves an extension being typed alone', () => {
    const draft = keys(keys(IT, '027654321'), ' int. 12');
    expect(draft.text).toBe('02 765 4321 int. 12');
    expect(entryFor(draft)).toBe('+39027654321;ext=12');
  });

  it.each(['+41 44 668 18 00', '0041 44 668 18 00', '+41 044 668 18 00'])(
    'moves the country on a pasted %s',
    (pasted) => {
      const draft = typedDraft(IT, pasted, pasted.length, 'IT');
      expect(draft.country).toBe('CH');
      expect(draft.text).not.toContain('+');
      expect(entryFor(draft)).toBe('+41446681800');
    },
  );

  it('moves the country once the code is typed, and keeps a shared one', () => {
    expect(keys(IT, '+41')).toMatchObject({ country: 'CH', text: '' });
    expect(keys(IT, '+1')).toMatchObject({ country: 'US', text: '' });
    expect(keys({ country: 'CA', text: '' }, '+1')).toMatchObject({ country: 'CA' });
    expect(keys({ country: 'VA', text: '' }, '+39')).toMatchObject({ country: 'VA' });
    expect(keys(IT, '+4')).toMatchObject({ country: 'IT', text: '+4' });
    expect(keys(IT, '+39324')).toMatchObject({ country: 'IT', text: '324' });
    expect(keys(IT, '+80012345678')).toMatchObject({ country: undefined, text: '+80012345678' });
  });

  it('does not take digits for a code while the caret is still before them', () => {
    const draft: PhoneDraft = { country: 'IT', text: '44 668 18 00' };
    expect(typedDraft(draft, '+44 668 18 00', 1, 'IT')).toEqual({
      country: 'IT',
      text: '+44 668 18 00',
      caret: 1,
    });
  });

  it('keeps the caret by the digit it was after when the code leaves the box', () => {
    const draft: PhoneDraft = { country: 'IT', text: '+4 44 668' };
    expect(typedDraft(draft, '+41 44 668', 3, 'IT')).toEqual({
      country: 'CH',
      text: '44 668',
      caret: 0,
    });
  });

  it('gives a plain number a country again after one that had none', () => {
    const none: PhoneDraft = { country: undefined, text: '+800 1' };
    expect(typedDraft(none, '3', 1, 'CH')).toMatchObject({ country: 'CH' });
  });
});

// Spacing as the keys arrive rebuilds the text from its digits: a bracket, a dash or a slash the
// person typed must never be lost that way, or another valid number is saved unflagged.
describe('typed key by key', () => {
  const rows = [
    ...ACCEPTED.map(([written]) => written),
    ...REFUSED,
    ...VOICEMAIL_DIGITS,
    ...TWO_NUMBERS,
    '02 7654321 (int. 12)',
    '02 765 4321 - est. 12',
    '(213) 373-4253',
    '02-7654-321-12',
  ].filter((written) => written.length < 60);
  const saved = (draft: PhoneDraft) => {
    const entry = entryFor(draft);
    return { number: e164Phone(entry), two: isTwoPhones(entry) };
  };

  it.each(rows)('%j saves what it saves pasted whole', (written) => {
    const pasted = typedDraft(IT, written, written.length, 'IT');
    const typed = keys(IT, written);
    expect(saved(typed)).toEqual(saved(pasted));
    // And the same once the box is left and tidied.
    expect(saved(tidyDraft(typed, entryFor(typed)))).toEqual(saved(pasted));
  });

  it('still spaces a number typed after a space behind its code', () => {
    expect(keys(IT, '+39 3248682055').text).toBe('324 868 2055');
  });
});

describe('leaving the box', () => {
  it.each([
    ['44 668 18 00', 'IT', '0041 44 668 18 00', 'CH', '44 668 18 00'],
    ['044 668 18 00', 'CH', '044 668 18 00', 'CH', '44 668 18 00'],
    ['4165550123', 'US', '4165550123', 'CA', '(416) 555-0123'],
  ] as const)('tidies a valid number (%s)', (_, country, text, into, shown) => {
    expect(tidyDraft({ country, text }, entryFor({ country, text }))).toEqual({
      country: into,
      text: shown,
    });
  });

  it('touches nothing it cannot read', () => {
    const draft: PhoneDraft = { country: 'IT', text: '12' };
    expect(tidyDraft(draft, '+39 12')).toBe(draft);
    // A stored value with no code is not read for the person.
    const legacy: PhoneDraft = { country: 'CH', text: '0141 123456' };
    expect(tidyDraft(legacy, '0141 123456')).toBe(legacy);
  });
});

describe('choosing a country', () => {
  it('reads the digits already written again, and loses none', () => {
    const swiss: PhoneDraft = { country: 'CH', text: '044 668 18 00' };
    const italian = chooseCountry(swiss, 'IT');
    expect(italian).toEqual({ country: 'IT', text: '044 668 18 00' });
    expect(chooseCountry(italian, 'CH')).toEqual(swiss);
    expect(chooseCountry({ country: 'IT', text: '+41 12' }, 'CH')).toEqual({
      country: 'CH',
      text: '12',
    });
    expect(chooseCountry({ country: undefined, text: '+800 1234 5678' }, 'IT')).toEqual({
      country: 'IT',
      text: '800 1234 5678',
    });
    expect(chooseCountry({ country: 'IT', text: '+4' }, 'CH')).toEqual({
      country: 'CH',
      text: '4',
    });
  });
});

describe('the list of countries', () => {
  const list = countryList('it');
  const found = (query: string) => searchCountries(list, query).map((country) => country.code);

  it('is searched by name with accents aside, by code and by letters', () => {
    expect(found('svizz')).toEqual(['CH']);
    expect(found('citta del')).toContain('VA');
    expect(found('39').slice(0, 2).sort()).toEqual(['IT', 'VA']);
    expect(found('+41')).toEqual(['CH']);
    expect(found('it')[0]).toBe('IT');
    expect(found('')).toHaveLength(getCountries().length);
    expect(found('zzz')).toEqual([]);
  });

  it('names every country in both languages, and draws its flag', () => {
    for (const language of ['it', 'en']) {
      expect(countryList(language).filter(({ code, name }) => name === code)).toEqual([]);
    }
    expect(getCountries().filter((code) => !(code in flags))).toEqual([]);
  });

  it('shows a number elsewhere as before', () => {
    expect(shownPhone('+393248682055')).toBe('+39 324 868 2055');
  });
});
