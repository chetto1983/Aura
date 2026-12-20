import type { TFunction } from 'i18next';
import { cronWords } from '../approvals/cadence';
import { cronOf, type ScheduleForm } from './scheduleForm';
import { zoneIsValid } from './zonedTime';

// scheduleWords.ts says a schedule in the operator's language: the board's row and the edit dialog
// share it.

const DAY_MS = 24 * 60 * 60 * 1000;
const A_SUNDAY = Date.UTC(2021, 7, 1);

export function weekdayName(weekday: number, language: string): string {
  return new Intl.DateTimeFormat(language, { weekday: 'long', timeZone: 'UTC' }).format(
    new Date(A_SUNDAY + weekday * DAY_MS),
  );
}

export function scheduleWords(form: ScheduleForm, language: string, t: TFunction): string {
  const { preset, time } = form;
  if (preset === 'once') return t('governance.scheduler.cadence.once');
  if (preset === 'interval') {
    return t('governance.scheduler.cadence.interval', { count: Number(form.everyMinutes) });
  }
  if (preset === 'custom') return cronWords(cronOf(form), language) ?? cronOf(form);
  if (preset === 'weekly') {
    const day = weekdayName(form.weekday, language);
    return t('governance.scheduler.cadence.weekly', { day, time });
  }
  return t(`governance.scheduler.cadence.${preset}`, { time });
}

/** An instant on the task's own clock: "dom 13 dic, 03:00". Empty for the zero time. */
export function runWords(instant: string | Date, timeZone: string, language: string): string {
  const date = new Date(instant);
  if (Number.isNaN(date.getTime()) || date.getUTCFullYear() < 1970) return '';
  return new Intl.DateTimeFormat(language, {
    weekday: 'short',
    day: 'numeric',
    month: 'short',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
    ...(zoneIsValid(timeZone) ? { timeZone } : {}),
  }).format(date);
}

const NAMED_KINDS = ['agent_job', 'reminder', 'message', 'mail_alert', 'memory_tidy'] as const;

/** A task's kind in words; a kind this build does not know shows as the server wrote it. */
export function kindLabel(kind: string, t: TFunction): string {
  const named = NAMED_KINDS.find((known) => known === kind);
  return named === undefined ? kind : t(`governance.scheduler.kind.${named}`);
}
