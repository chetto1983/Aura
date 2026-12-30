import { describe, expect, it } from 'vitest';
import { e164Phone, isTwoPhones } from './phone';
import { ACCEPTED, REFUSED, TWO_NUMBERS, VOICEMAIL_DIGITS } from '@/test/phoneRows';

// The page reads the service's cases to the same results, whatever the browser, since a number
// without its code is Italian (W61).

describe('one number, read as the service reads it', () => {
  it.each(ACCEPTED)('%j is %s', (written, kept) => {
    expect(e164Phone(written)).toBe(kept);
    expect(e164Phone(kept)).toBe(kept);
  });

  it.each(REFUSED)('%j is no number', (written) => {
    expect(e164Phone(written)).toBeNull();
    expect(isTwoPhones(written)).toBe(false);
  });

  // The metadata calls 11 and 12 digits that begin with 3 an Italian voicemail: a foreign number
  // written without its code would become an Italian one nobody has.
  it.each(VOICEMAIL_DIGITS)('%j, taken only for a voicemail, is no number', (written) => {
    expect(e164Phone(written)).toBeNull();
    // Written with its code it is what the person says it is.
    expect(e164Phone(`+${written}`)).not.toBeNull();
  });

  it.each(TWO_NUMBERS)('%j may be two numbers, and is not guessed', (written) => {
    expect(isTwoPhones(written)).toBe(true);
    expect(e164Phone(written)).toBeNull();
  });
});
