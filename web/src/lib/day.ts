/** The local calendar day of a wall-clock time, as YYYY-MM-DD, to compare with a close date. */
export function localDay(ms: number): string {
  const date = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${String(date.getFullYear())}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** The reader's own day of a moment such as `created_at`: its first ten characters are UTC's. A
 * plain date keeps the day it names and goes to formatDay as it is. */
export function formatMomentDay(iso: string, language: string): string {
  return formatDay(localDay(Date.parse(iso)), language);
}

export function formatDay(day: string, language: string): string {
  if (day === '') return '';
  return new Intl.DateTimeFormat(language, {
    day: 'numeric',
    month: 'short',
    year: 'numeric',
  }).format(new Date(`${day}T12:00:00`));
}

/** A value that names a day, as YYYY-MM-DD: any other would make formatting throw. */
export function isDay(key: string): boolean {
  return /^\d{4}-\d{2}-\d{2}$/.test(key) && !Number.isNaN(Date.parse(`${key}T12:00:00`));
}

/** A day as short as it can be read beside another: its year only when it is not the other's. */
export function shortDay(day: string, language: string, beside: string): string {
  if (day.slice(0, 4) !== beside.slice(0, 4)) return formatDay(day, language);
  return new Intl.DateTimeFormat(language, { day: 'numeric', month: 'short' }).format(
    new Date(`${day}T12:00:00`),
  );
}
