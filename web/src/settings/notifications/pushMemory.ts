// What this browser remembers about its notifications: the chat's offer (NotifyOffer), and who had
// them on here. A storage that refuses costs only the memory across starts.

const RAISED_KEY = 'aura.push.offer.raised';
const REFUSED_KEY = 'aura.push.offer.later';
/** One key for each person, by identity id. */
const ON_KEY = 'aura.push.on.';

function kept(key: string): boolean {
  try {
    return localStorage.getItem(key) !== null;
  } catch {
    return false;
  }
}

function keep(key: string): void {
  try {
    localStorage.setItem(key, '1');
  } catch {
    // Nothing to do about it.
  }
}

/** A card or a question was raised here. */
export const cardWasRaised = () => kept(RAISED_KEY);
export const keepCardRaised = () => {
  keep(RAISED_KEY);
};

/** The person said "Non ora", turned the switch off by hand, or removed this device from another
 * one. A sign-out is none of these. */
export const offerWasRefused = () => kept(REFUSED_KEY);
export const keepOfferRefused = () => {
  keep(REFUSED_KEY);
};

/** The identities of who had the notifications on here and did not turn them off. */
export function peopleWithPush(): readonly string[] {
  try {
    return Object.keys(localStorage)
      .filter((key) => key.startsWith(ON_KEY))
      .map((key) => key.slice(ON_KEY.length));
  } catch {
    return [];
  }
}

export const keepPushOn = (person: string) => {
  keep(ON_KEY + person);
};

export function forgetEveryPushOn(): void {
  for (const person of peopleWithPush()) forgetPushOn(person);
}

export function forgetPushOn(person: string): void {
  try {
    localStorage.removeItem(ON_KEY + person);
  } catch {
    // The server's mark still refuses the device.
  }
}
