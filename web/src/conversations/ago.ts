/** How long ago a chat was used, as short as its row: minutes, hours, the day, then the date. */
export function ago(iso: string, language: string, justNow: string, now = Date.now()): string {
  const at = Date.parse(iso);
  if (Number.isNaN(at)) return '';
  const minutes = Math.floor((now - at) / 60_000);
  if (minutes < 1) return justNow;
  if (minutes < 60) return `${String(minutes)} min`;
  if (minutes < 24 * 60) return `${String(Math.floor(minutes / 60))}h`;
  return new Intl.DateTimeFormat(
    language,
    minutes < 7 * 24 * 60 ? { weekday: 'short' } : { day: 'numeric', month: 'short' },
  ).format(at);
}
