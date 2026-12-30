import i18n from 'i18next';
import {
  isSupportedCountry,
  parsePhoneNumberFromString,
  type CountryCode,
  type PhoneNumber,
} from 'libphonenumber-js/max';

/**
 * Relaticle validates each phone with laravel-phone's `phone:AUTO` rule (custom-fields 3.18.5,
 * PhoneFieldType): libphonenumber reads the number on its own, so only one written with its
 * country code passes (measured 2026-12-08). A number written without one is Italian (W61), here
 * as in the service, and is written in E.164, the form Relaticle stores.
 */
export const HOME: CountryCode = 'IT';

/** How an extension is written: "int." (interno) in Italian, where the library writes "ext." for
 * every country. Both are read back. */
export function extensionWords() {
  return i18n.resolvedLanguage === 'it'
    ? { formatExtension: (number: string, extension: string) => `${number} int. ${extension}` }
    : {};
}

/** The browser language's country, its own or the likeliest one ("it" reads as Italy). */
export function browserRegion(language = navigator.language): CountryCode | undefined {
  const region = new Intl.Locale(language).maximize().region;
  return region !== undefined && isSupportedCountry(region) ? region : undefined;
}

// The service's reader, internal/crm/phone_number.go, on the same Google metadata: a number, with
// or without its code, and an extension after it. The library alone would pick a number out of any
// sentence, and the words around it would be lost on save.
const ONE_NUMBER =
  /^(?:tel:)?(?:[ (]*(\+\P{L}+?)|(\(? *\d\P{L}*?))(?:[ ,;(-]*(?:;ext=|(?:ext|est|interno|int)[.:]?|x) *(\d{1,7}) *\)?)?$/iu;
/** What may be a second number, or an extension nobody named: "/8", " - 12", "(12)". */
const AFTER_NUMBER = /(?:\/ *\d{1,2}|(?: [\p{Pd}−] *|[\p{Pd}−] +)\d{1,3}|\( *\d{1,3} *\)) *$/u;
const LONGEST = 250;

function parsed(written: string, region: CountryCode): PhoneNumber | undefined {
  return parsePhoneNumberFromString(written, { defaultCountry: region, extract: false });
}

/** The number valid for its country, read as written or else without a zero in brackets. */
function validOne(written: string, extension: string, region: CountryCode): PhoneNumber | null {
  const number = parsed(written + extension, region);
  const shorter = written.replace('(0)', '');
  const abroad = shorter === written ? undefined : parsed(shorter + extension, region);
  // Who writes the zero of a mobile in brackets means it goes, though a town has that number too.
  if (
    abroad?.countryCallingCode === '39' &&
    abroad.nationalNumber.length >= 10 &&
    abroad.getType() === 'MOBILE'
  ) {
    return abroad;
  }
  const found = number?.isValid() === true ? number : abroad?.isValid() === true ? abroad : null;
  // The metadata calls 11 and 12 digits that begin with 3 an Italian voicemail: without "+" or
  // "00" that is a foreign number whose code lost its sign, not a number.
  const coded = /^[( ]*(\+|00)/.test(written);
  return !coded && found?.getType() === 'VOICEMAIL' ? null : found;
}

/** How many digits of the number are not its area code. */
function subscriberLength(number: PhoneNumber): number {
  const groups = number
    .formatInternational()
    .replace(/ ext\..*$/, '')
    .split(/\D+/)
    .filter(Boolean);
  if (groups.length <= 2) return number.nationalNumber.length;
  const mobile = number.countryCallingCode === '54' && number.getType() === 'MOBILE';
  const area = (groups[1] ?? '').length + (mobile ? (groups[2] ?? '').length : 0);
  return number.nationalNumber.length - area;
}

/** Whether what begins at last is a second number. It is a part of the first when there is no
 * number without it, or when the same separator stands inside the number too, and not only after
 * the area code. One digit alone never is. */
function isAnother(written: string, last: number, region: CountryCode): boolean {
  if (judge(written.slice(0, last), region) === null) return false;
  const groups = [...written.matchAll(/\d+/g)];
  const end = groups.length - 1;
  const number = validOne(written, '', region);
  if (number === null || (groups[end]?.[0].length ?? 0) === 1) return true;
  const subscriber = subscriberLength(number);
  const separator = (i: number) =>
    written.slice(
      (groups[i - 1]?.index ?? 0) + (groups[i - 1]?.[0].length ?? 0),
      groups[i]?.index ?? 0,
    );
  for (let i = end, after = 0; i > 0; i -= 1) {
    after += groups[i]?.[0].length ?? 0;
    if (after >= subscriber) break;
    if (i < end && separator(i) === separator(end)) return false;
  }
  return true;
}

function judge(entry: string, region: CountryCode): PhoneNumber | 'two' | null {
  if (entry.length > LONGEST) return null;
  // Marks that come with a number copied from another program go, and every blank is a space.
  const parts = ONE_NUMBER.exec(
    entry
      .replace(/\p{Cf}/gu, '')
      .replace(/\s/g, ' ')
      .trim(),
  );
  if (parts === null) return null;
  // The Go library reads "+0039" as +39; this one has to be told.
  const written = (parts[1] ?? parts[2] ?? '').replace(/^\+00/, '+');
  const last = AFTER_NUMBER.exec(written);
  if (last !== null && isAnother(written, last.index, region)) return 'two';
  return validOne(written, parts[3] === undefined ? '' : `;ext=${parts[3]}`, region);
}

/** The whole entry as one valid number; one with no country code is read in the region. */
export function readPhone(entry: string, region: CountryCode = HOME): PhoneNumber | null {
  const number = judge(entry, region);
  return number === 'two' ? null : number;
}

/** Whether the entry may be two numbers, which is not guessed. */
export function isTwoPhones(entry: string, region: CountryCode = HOME): boolean {
  return judge(entry, region) === 'two';
}

/** The number as Relaticle stores it (`+390141123456`, `;ext=12` kept), null when it is not one
 * phone number. */
export function e164Phone(entry: string, region: CountryCode = HOME): string | null {
  const number = readPhone(entry, region);
  if (number === null) return null;
  return number.ext === undefined ? number.number : `${number.number};ext=${number.ext}`;
}

/** The number as a person reads it, with its country code (`+39 0141 123456`); null when it is
 * not a phone number. */
export function shownPhone(entry: string, region: CountryCode = HOME): string | null {
  return readPhone(entry, region)?.formatInternational(extensionWords()) ?? null;
}

/** A stored value as a person reads it: each E.164 number in it ("+39…, +49…", Relaticle's
 * history label) in its international form, any other text as it is. */
export function readablePhones(text: string): string {
  return text
    .split(', ')
    .map((part) => (part.startsWith('+') ? (shownPhone(part) ?? part) : part))
    .join(', ');
}
