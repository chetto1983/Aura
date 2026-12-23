// What this browser remembers about the chat's offer (NotifyOffer). A storage that refuses costs
// only the memory across starts.

const RAISED_KEY = 'aura.push.offer.raised';
const REFUSED_KEY = 'aura.push.offer.later';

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

/** The person said "Non ora", or turned the switch off by hand. A sign-out is neither. */
export const offerWasRefused = () => kept(REFUSED_KEY);
export const keepOfferRefused = () => {
  keep(REFUSED_KEY);
};
