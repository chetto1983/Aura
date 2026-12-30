import {
  isSupportedCountry,
  parsePhoneNumberFromString,
  type CountryCode,
  type PhoneNumber,
} from 'libphonenumber-js/max';

/**
 * Relaticle validates each phone with laravel-phone's `phone:AUTO` rule (custom-fields 3.18.5,
 * PhoneFieldType): libphonenumber reads the number on its own, so only one written with its
 * country code passes. "0141 123456" is refused and "+39 0141 123456" is taken (measured
 * 2026-12-08 with libphonenumber-js, which carries the same Google metadata). A number typed
 * without its code is read as it is dialled in the browser's country, and written in E.164, the
 * form Relaticle stores.
 */

/** The browser language's country, its own or the likeliest one ("it" reads as Italy). */
export function browserRegion(language = navigator.language): CountryCode | undefined {
  const region = new Intl.Locale(language).maximize().region;
  return region !== undefined && isSupportedCountry(region) ? region : undefined;
}

/** The whole entry as one number. Left to itself the library picks a number out of any text,
 * and the words around it would be lost on save. */
export function readPhone(entry: string, region?: CountryCode): PhoneNumber | null {
  const number = parsePhoneNumberFromString(entry.trim(), {
    ...(region === undefined ? {} : { defaultCountry: region }),
    extract: false,
  });
  return number?.isValid() === true ? number : null;
}

/** The number as Relaticle stores it (`+390141123456`, `;ext=12` kept), null when it is not a
 * phone number. */
export function e164Phone(entry: string, region = browserRegion()): string | null {
  const number = readPhone(entry, region);
  if (number === null) return null;
  return number.ext === undefined ? number.number : `${number.number};ext=${number.ext}`;
}

/** The number as a person reads it, with its country code (`+39 0141 123456`); null when it is
 * not a phone number. */
export function shownPhone(entry: string, region = browserRegion()): string | null {
  return readPhone(entry, region)?.formatInternational() ?? null;
}

/** A stored value as a person reads it: each E.164 number in it ("+39…, +49…", Relaticle's
 * history label) in its international form, any other text as it is. */
export function readablePhones(text: string): string {
  return text
    .split(', ')
    .map((part) => (part.startsWith('+') ? (shownPhone(part) ?? part) : part))
    .join(', ');
}
