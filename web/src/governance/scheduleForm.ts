import type { SchedulerEditRequest, SchedulerTask } from './governanceApi';
import { instantOf, wallTimeIn, zoneIsValid, type WallTime } from './zonedTime';

// scheduleForm.ts is the edit dialog's reading of a schedule: the cadences a person names, and
// `custom` for every cron that is not exactly one of them. A custom expression is sent back as it
// was read, so an edit never rewrites a schedule it does not understand.

export const PRESETS = ['once', 'daily', 'weekdays', 'weekly', 'interval', 'custom'] as const;
export type Preset = (typeof PRESETS)[number];

export interface ScheduleForm {
  readonly preset: Preset;
  /** HH:MM, the shape <input type="time"> reads and writes. */
  readonly time: string;
  /** 0 is Sunday, as in cron. */
  readonly weekday: number;
  readonly everyMinutes: string;
  /** YYYY-MM-DDTHH:MM in the task's zone, the shape of <input type="datetime-local">. */
  readonly at: string;
  readonly cron: string;
}

export type ScheduledTask = Pick<
  SchedulerTask,
  'ScheduleKind' | 'CronExpr' | 'EveryMinutes' | 'RunAt' | 'TZ' | 'NextRunAt'
>;

const PRESET_CRON = /^(\d{1,2}) (\d{1,2}) \* \* (\*|1-5|[0-6])$/;
const DAY_MS = 24 * 60 * 60 * 1000;

const pad = (n: number) => String(n).padStart(2, '0');

function localInput(instant: Date, timeZone: string): string {
  const w = wallTimeIn(instant, timeZone);
  return `${String(w.year)}-${pad(w.month)}-${pad(w.day)}T${pad(w.hour)}:${pad(w.minute)}`;
}

function clockOf(time: string): { readonly hour: number; readonly minute: number } {
  const [hour = 0, minute = 0] = time.split(':').map(Number);
  return { hour, minute };
}

export function cronOf(form: ScheduleForm): string {
  const { hour, minute } = clockOf(form.time);
  const at = `${String(minute)} ${String(hour)} * *`;
  if (form.preset === 'daily') return `${at} *`;
  if (form.preset === 'weekdays') return `${at} 1-5`;
  if (form.preset === 'weekly') return `${at} ${String(form.weekday)}`;
  return form.cron;
}

function cronPreset(days: string): Preset {
  if (days === '*') return 'daily';
  return days === '1-5' ? 'weekdays' : 'weekly';
}

export function readSchedule(task: ScheduledTask): ScheduleForm {
  const oneShot = task.RunAt !== '' && !task.RunAt.startsWith('0001') && zoneIsValid(task.TZ);
  const base: ScheduleForm = {
    preset: 'custom',
    time: '09:00',
    weekday: 1,
    everyMinutes: String(task.EveryMinutes || 60),
    at: oneShot ? localInput(new Date(task.RunAt), task.TZ) : '',
    cron: task.CronExpr,
  };
  if (task.ScheduleKind === 'at') return { ...base, preset: 'once' };
  if (task.ScheduleKind === 'every') return { ...base, preset: 'interval' };
  const match = PRESET_CRON.exec(task.CronExpr);
  if (match === null) return base;
  const [minute, hour, days = '*'] = match.slice(1);
  if (Number(hour) > 23 || Number(minute) > 59) return base;
  const preset = cronPreset(days);
  const read: ScheduleForm = {
    ...base,
    preset,
    time: `${pad(Number(hour))}:${pad(Number(minute))}`,
    weekday: preset === 'weekly' ? Number(days) : base.weekday,
  };
  // "00 03 * * 0" means the same as "0 3 * * 0" but is not what this form would write back.
  return cronOf(read) === task.CronExpr ? read : base;
}

function wallOf(local: string): WallTime | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(local);
  if (match === null) return null;
  const [year = 0, month = 0, day = 0, hour = 0, minute = 0] = match.slice(1).map(Number);
  return { year, month, day, hour, minute };
}

/** Whether the form names a schedule the server could accept. The server stays the judge. */
export function formIsComplete(form: ScheduleForm, timeZone: string): boolean {
  if (!zoneIsValid(timeZone)) return false;
  if (form.preset === 'once') return wallOf(form.at) !== null;
  if (form.preset === 'interval') {
    const minutes = Number(form.everyMinutes);
    return Number.isInteger(minutes) && minutes >= 5;
  }
  if (form.preset === 'custom') return form.cron.trim() !== '';
  return /^\d{2}:\d{2}/.test(form.time);
}

type ScheduleFields = Pick<SchedulerEditRequest, 'schedule_kind' | 'cron' | 'every_minutes' | 'at'>;

export function writeSchedule(
  form: ScheduleForm,
  task: ScheduledTask,
  timeZone: string,
): ScheduleFields {
  if (form.preset === 'interval') {
    return { schedule_kind: 'every', every_minutes: Number(form.everyMinutes) };
  }
  if (form.preset === 'once') {
    // The input holds minutes; an untouched instant goes back whole, seconds included.
    const untouched = form.at === readSchedule(task).at && timeZone === task.TZ;
    const wall = wallOf(form.at);
    const at = untouched || wall === null ? task.RunAt : instantOf(wall, timeZone).toISOString();
    return { schedule_kind: 'at', at };
  }
  return { schedule_kind: 'cron', cron: cronOf(form) };
}

/**
 * The next run the dialog can name by itself. Null when there is none to come, and for a custom
 * cron, which the server computes.
 */
export function nextRunOf(
  form: ScheduleForm,
  task: ScheduledTask,
  timeZone: string,
  now: Date,
): Date | null {
  if (!formIsComplete(form, timeZone) || form.preset === 'custom') return null;
  if (form.preset === 'interval') {
    const stored = new Date(task.NextRunAt);
    const unchanged =
      task.ScheduleKind === 'every' && Number(form.everyMinutes) === task.EveryMinutes;
    // The server keeps the run of an interval nobody changed; a new one counts from now.
    if (unchanged && stored > now) return stored;
    return new Date(now.getTime() + Number(form.everyMinutes) * 60_000);
  }
  if (form.preset === 'once') {
    const wall = wallOf(form.at);
    const run = wall === null ? null : instantOf(wall, timeZone);
    return run !== null && run > now ? run : null;
  }
  const today = wallTimeIn(now, timeZone);
  const midnight = Date.UTC(today.year, today.month - 1, today.day);
  for (let ahead = 0; ahead <= 14; ahead += 1) {
    const date = new Date(midnight + ahead * DAY_MS);
    const weekday = date.getUTCDay();
    if (form.preset === 'weekdays' && (weekday === 0 || weekday === 6)) continue;
    if (form.preset === 'weekly' && weekday !== form.weekday) continue;
    const wall = {
      year: date.getUTCFullYear(),
      month: date.getUTCMonth() + 1,
      day: date.getUTCDate(),
      ...clockOf(form.time),
    };
    const run = instantOf(wall, timeZone);
    // An hour the clocks skip in spring does not exist that day, and the server skips the day too.
    if (run > now && wallTimeIn(run, timeZone).hour === wall.hour) return run;
  }
  return null;
}
