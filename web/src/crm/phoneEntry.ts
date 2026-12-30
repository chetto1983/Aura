import {
  AsYouType,
  getCountries,
  getCountryCallingCode,
  isSupportedCountry,
  type CountryCode,
  type PhoneNumber,
} from 'libphonenumber-js/max';
import metadata from 'libphonenumber-js/max/metadata';
import { browserRegion, e164Phone, extensionWords, HOME, readPhone } from './phone';

/**
 * A phone box: a country and the text beside its fixed prefix. The form holds one string per box
 * (entryFor), which crmForm.ts reads again on its own, so it carries its country code: E.164, or
 * for a number that is not one the code and the text, which the form refuses to send. The exception
 * is in entryFor: digits that only an Italian voicemail would take stay as typed, and are refused.
 * A text that starts with "+" (or "00") names its own code and shows no prefix.
 */
export interface PhoneDraft {
  /** None for a number that has no country (+800) or whose code is not known. */
  readonly country: CountryCode | undefined;
  readonly text: string;
}

const CHOSEN_KEY = 'aura.crm.phone-country';

/** The country an empty box starts from: the last chosen on this device, else the browser
 * language's, else Italy. */
export function defaultCountry(): CountryCode {
  try {
    const chosen = localStorage.getItem(CHOSEN_KEY);
    if (chosen !== null && isSupportedCountry(chosen)) return chosen;
  } catch {
    // No storage (a private window that refuses it): the browser's country serves.
  }
  return browserRegion() ?? 'IT';
}

export function rememberCountry(country: CountryCode): void {
  try {
    localStorage.setItem(CHOSEN_KEY, country);
  } catch {
    // Not remembered: the next empty box starts from the browser's country.
  }
}

export function isInternational(text: string): boolean {
  return /^\s*(\+|00)/.test(text);
}

function withPlus(text: string): string {
  return text.trim().replace(/^00/, '+');
}

function digitsOf(text: string): string {
  return text.replace(/\D/g, '');
}

function mainCountry(code: string, preferred: CountryCode | undefined): CountryCode | undefined {
  if (preferred !== undefined && getCountryCallingCode(preferred) === code) return preferred;
  const first = metadata.country_calling_codes[code]?.[0];
  return first !== undefined && isSupportedCountry(first) ? first : undefined;
}

/** The calling code an international text starts with: its country, the text after it, and where
 * the code ends; null while no code is complete. */
function takeCode(text: string, preferred: CountryCode | undefined) {
  const reader = new AsYouType();
  reader.input(withPlus(text));
  const code = reader.getCallingCode();
  if (code === undefined) return null;
  let end = /^\s*(\+|00)/.exec(text)?.[0].length ?? 0;
  for (let left = code.length; left > 0 && end < text.length; end += 1) {
    if (/\d/.test(text.charAt(end))) left -= 1;
  }
  return {
    country: reader.getCountry() ?? mainCountry(code, preferred),
    rest: text.slice(end).replace(/^[\s.\-/)]+/, ''),
    end,
  };
}

/** A valid number as the box shows it beside its prefix: as the country writes it, unless that
 * adds a trunk digit the prefix replaces ("044" after +41). */
function shownText(number: PhoneNumber): string {
  const national = number.formatNational(extensionWords());
  return digitsOf(national) === `${number.nationalNumber}${number.ext ?? ''}`
    ? national
    : number.formatInternational(extensionWords()).replace(/^\+\d+\s*/, '');
}

/** The box a stored value opens in; an empty one starts from the fallback. */
export function draftOf(stored: string, fallback: CountryCode): PhoneDraft {
  const text = stored.trim();
  if (!text.startsWith('+')) return { country: text === '' ? fallback : HOME, text };
  const number = readPhone(text);
  if (number !== null) {
    if (number.country === undefined) {
      return { country: undefined, text: number.formatInternational(extensionWords()) };
    }
    const draft = { country: number.country, text: shownText(number) };
    return entryFor(draft) === e164Phone(text) ? draft : { country: undefined, text };
  }
  const taken = takeCode(text, fallback);
  return taken?.country === undefined
    ? { country: undefined, text }
    : { country: taken.country, text: taken.rest };
}

/** The string the form holds for a box. */
export function entryFor({ country, text }: PhoneDraft): string {
  const typed = text.trim();
  if (typed === '') return '';
  if (isInternational(typed) || country === undefined) {
    const international = withPlus(typed);
    return e164Phone(international) ?? international;
  }
  const national = e164Phone(typed, country);
  if (national !== null) return national;
  const prefixed = `+${getCountryCallingCode(country)} ${typed}`;
  // The one text kept without its code: digits that pass only as an Italian voicemail. With the
  // "+39" the guard would not see them; bare they are read as Italian, and refused.
  if (getCountryCallingCode(country) === '39' && readPhone(prefixed)?.getType() === 'VOICEMAIL') {
    return typed;
  }
  return e164Phone(prefixed) ?? prefixed;
}

/** The digits as the country spaces them so far, or bare where it cannot. */
function layout(digits: string, country: CountryCode): string {
  const national = new AsYouType(country).input(digits);
  if (/\D/.test(national) && digitsOf(national) === digits) return national;
  // Typed without the trunk digit, as the visible prefix invites: spaced as after the code.
  const code = getCountryCallingCode(country);
  const after = new AsYouType().input(`+${code}${digits}`).slice(code.length + 1);
  return digitsOf(after) === digits ? after.trim() : digits;
}

/** The box after the person changed its text. A complete calling code leaves the text for the
 * country button; the digits are spaced only when a digit is added at the end, so that the caret
 * never moves from where the person left it, and only while the text before it is the spacing's own:
 * spacing again is rebuilding from the digits, and a bracket, dash or slash the person typed would
 * be lost, leaving another number. A paste stays as written until the box is left. */
export function typedDraft(
  previous: PhoneDraft,
  next: string,
  caret: number,
  fallback: CountryCode,
): PhoneDraft & { readonly caret: number } {
  let country = previous.country ?? fallback;
  let text = next;
  let at = caret;
  if (isInternational(next)) {
    const taken = takeCode(next, previous.country);
    // A caret still before the code: digits of a number are being given a "+", not read yet.
    if (taken === null || caret < taken.end) return { country: previous.country, text, caret };
    if (taken.country === undefined) return { country: undefined, text, caret };
    country = taken.country;
    text = taken.rest;
    at = Math.max(0, caret - (next.length - text.length));
  }
  const keyed = next.length === previous.text.length + 1 && next.startsWith(previous.text);
  const before = previous.text.trimStart();
  if (
    keyed &&
    caret === next.length &&
    /\d$/.test(text) &&
    before === layout(digitsOf(before), country)
  ) {
    text = layout(digitsOf(text), country);
    at = text.length;
  }
  return { country, text, caret: at };
}

/** The box once it is left: a valid number laid out as its own country writes it. */
export function tidyDraft(draft: PhoneDraft, entry: string): PhoneDraft {
  // An entry with no code is a stored value nobody touched: it is not read for them.
  if (!entry.startsWith('+') || readPhone(entry) === null) return draft;
  return draftOf(entry, draft.country ?? defaultCountry());
}

/** The box under a country picked from the list: the digits written stay and are read again. */
export function chooseCountry(draft: PhoneDraft, country: CountryCode): PhoneDraft {
  if (!isInternational(draft.text)) return { country, text: draft.text };
  const taken = takeCode(draft.text, country);
  // A code with no country (+800) stays in the text as digits: nothing typed is dropped.
  return {
    country,
    text: taken?.country === undefined ? draft.text.replace(/^\s*(\+|00)\s*/, '') : taken.rest,
  };
}

export interface PhoneCountry {
  readonly code: CountryCode;
  readonly name: string;
  readonly dial: string;
}

const lists = new Map<string, readonly PhoneCountry[]>();

/** Every country with its name in the language and its code, by name. Built once a language:
 * each phone box asks for it on every keystroke. */
export function countryList(language: string): readonly PhoneCountry[] {
  const known = lists.get(language);
  if (known !== undefined) return known;
  const names = new Intl.DisplayNames([language], { type: 'region' });
  const list = getCountries()
    .map((code) => ({ code, name: names.of(code) ?? code, dial: getCountryCallingCode(code) }))
    .sort((a, b) => a.name.localeCompare(b.name, language));
  lists.set(language, list);
  return list;
}

function folded(text: string): string {
  return text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
}

/** The countries a search finds: by calling code ("39", "+39"), else by name (accents aside) or
 * by their two letters, those first. */
export function searchCountries(
  list: readonly PhoneCountry[],
  query: string,
): readonly PhoneCountry[] {
  const wanted = folded(query.trim());
  if (wanted === '') return list;
  if (/^\+?\d+$/.test(wanted)) {
    const dial = wanted.replace('+', '');
    return list
      .filter((country) => country.dial.startsWith(dial))
      .sort((a, b) => a.dial.length - b.dial.length);
  }
  const rank = (country: PhoneCountry) => {
    if (country.code.toLowerCase() === wanted) return 0;
    return folded(country.name).startsWith(wanted) ? 1 : 2;
  };
  return list
    .filter(
      (country) => country.code.toLowerCase() === wanted || folded(country.name).includes(wanted),
    )
    .sort((a, b) => rank(a) - rank(b));
}
