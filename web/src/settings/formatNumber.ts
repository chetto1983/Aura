// The settings pages' numbers, written the reader's way.

function format(value: number, language: string, options: Intl.NumberFormatOptions): string {
  // Italian groups four digits only when asked to.
  return new Intl.NumberFormat(language, { useGrouping: true, ...options }).format(value);
}

/** Cents, except from a thousand up (compact) and under a cent, where the precision grows until
 * the first significant digit shows. */
export function formatUsd(value: number, language: string): string {
  const abs = Math.abs(value);
  const money = { style: 'currency', currency: 'USD', currencyDisplay: 'narrowSymbol' } as const;
  if (abs >= 1000) {
    return format(value, language, { ...money, notation: 'compact', maximumFractionDigits: 1 });
  }
  const digits = abs === 0 || abs >= 0.01 ? 2 : Math.min(12, 2 - Math.floor(Math.log10(abs)));
  return format(value, language, {
    ...money,
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  });
}

/** A price per piece: four significant digits below a dollar, cents from there, so that the two
 * ends of a range a fraction of a cent apart stay two. */
export function formatPrice(value: number, language: string): string {
  const abs = Math.abs(value);
  return format(value, language, {
    style: 'currency',
    currency: 'USD',
    currencyDisplay: 'narrowSymbol',
    minimumFractionDigits: 2,
    maximumFractionDigits:
      abs === 0 || abs >= 1 ? 2 : Math.min(12, 3 - Math.floor(Math.log10(abs))),
  });
}

/** `percent` in percent units. One decimal below a hundred, none from there. */
export function formatPercent(
  percent: number,
  language: string,
  signDisplay: 'auto' | 'exceptZero' = 'auto',
): string {
  const digits = Math.abs(percent) >= 100 ? 0 : 1;
  return format(percent / 100, language, {
    style: 'percent',
    signDisplay,
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  });
}

/** `percent` in percent units, for a figure nobody reads to the decimal. */
export function formatWholePercent(percent: number, language: string): string {
  return format(percent / 100, language, { style: 'percent', maximumFractionDigits: 0 });
}

export function formatCount(value: number, language: string): string {
  return format(value, language, { notation: 'compact', maximumFractionDigits: 1 });
}
