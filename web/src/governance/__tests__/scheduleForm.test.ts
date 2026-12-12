import { describe, expect, it } from 'vitest';
import i18n from '../../i18n/i18n';
import { formIsComplete, nextRunOf, readSchedule, writeSchedule } from '../scheduleForm';
import type { ScheduledTask, ScheduleForm } from '../scheduleForm';
import { runWords, scheduleWords } from '../scheduleWords';
import { editedPayload, payloadTitle } from '../schedulerPayload';
import { instantOf, wallTimeIn, zoneIsValid } from '../zonedTime';

const ZERO = '0001-01-01T00:00:00Z';
const ROME = 'Europe/Rome';

function task(over: Partial<ScheduledTask> = {}): ScheduledTask {
  return {
    ScheduleKind: 'cron',
    CronExpr: '',
    EveryMinutes: 0,
    RunAt: ZERO,
    NextRunAt: ZERO,
    TZ: ROME,
    ...over,
  };
}

describe('reading a schedule', () => {
  it.each([
    ['0 3 * * *', 'daily', '03:00'],
    ['30 7 * * 1-5', 'weekdays', '07:30'],
    ['0 3 * * 0', 'weekly', '03:00'],
  ])('%s is the preset %s', (cron, preset, time) => {
    expect(readSchedule(task({ CronExpr: cron }))).toMatchObject({ preset, time });
  });

  it.each([
    '0 3 * * 7',
    '00 03 * * 0',
    '*/15 * * * *',
    '0 3 1 1 *',
    '0 9 * * 1,3',
    '0 25 * * *',
    '0 9 * * MON',
    ' 0 9 * * 1',
  ])('%s opens as custom and goes back unchanged', (cron) => {
    const stored = task({ CronExpr: cron });
    const form = readSchedule(stored);
    expect(form.preset).toBe('custom');
    expect(writeSchedule(form, stored, ROME)).toEqual({ schedule_kind: 'cron', cron });
  });

  it.each(['0 3 * * *', '30 7 * * 1-5', '5 22 * * 6'])('%s round trips as a preset', (cron) => {
    const stored = task({ CronExpr: cron });
    expect(writeSchedule(readSchedule(stored), stored, ROME)).toEqual({
      schedule_kind: 'cron',
      cron,
    });
  });

  it('keeps the interval, and the seconds of an untouched one-shot', () => {
    const every = task({ ScheduleKind: 'every', EveryMinutes: 15 });
    expect(writeSchedule(readSchedule(every), every, ROME)).toEqual({
      schedule_kind: 'every',
      every_minutes: 15,
    });
    const once = task({ ScheduleKind: 'at', RunAt: '2026-09-07T10:22:10Z' });
    const form = readSchedule(once);
    expect(form.at).toBe('2026-09-07T12:22');
    expect(writeSchedule(form, once, ROME)).toEqual({
      schedule_kind: 'at',
      at: '2026-09-07T10:22:10Z',
    });
    expect(writeSchedule({ ...form, at: '2026-12-07T12:30' }, once, ROME)).toEqual({
      schedule_kind: 'at',
      at: '2026-12-07T11:30:00.000Z',
    });
  });
});

describe('completeness and the next run', () => {
  const weekly = readSchedule(task({ CronExpr: '0 3 * * 0' }));
  const now = new Date('2026-12-12T14:00:00Z');

  it('refuses a zone, an interval or a date the server would refuse', () => {
    expect(formIsComplete(weekly, ROME)).toBe(true);
    expect(formIsComplete(weekly, 'Roma')).toBe(false);
    expect(formIsComplete({ ...weekly, preset: 'interval', everyMinutes: '4' }, ROME)).toBe(false);
    expect(formIsComplete({ ...weekly, preset: 'interval', everyMinutes: '7.5' }, ROME)).toBe(
      false,
    );
    expect(formIsComplete({ ...weekly, preset: 'once', at: '' }, ROME)).toBe(false);
    expect(formIsComplete({ ...weekly, preset: 'custom', cron: ' ' }, ROME)).toBe(false);
    expect(formIsComplete({ ...weekly, time: '' }, ROME)).toBe(false);
  });

  it('names the next run on the clock of the zone', () => {
    const next = (over: Partial<ScheduleForm>) =>
      nextRunOf({ ...weekly, ...over }, task(), ROME, now)?.toISOString();
    expect(next({})).toBe('2026-12-13T02:00:00.000Z');
    expect(next({ weekday: 6 })).toBe('2026-12-19T02:00:00.000Z');
    expect(next({ preset: 'weekdays' })).toBe('2026-12-14T02:00:00.000Z');
    expect(next({ preset: 'daily', time: '16:00' })).toBe('2026-12-12T15:00:00.000Z');
    expect(next({ preset: 'interval', everyMinutes: '30' })).toBe('2026-12-12T14:30:00.000Z');
    expect(next({ preset: 'once', at: '2026-12-24T20:00' })).toBe('2026-12-24T19:00:00.000Z');
    expect(nextRunOf({ ...weekly, preset: 'custom' }, task(), ROME, now)).toBeNull();
    expect(next({ preset: 'once', at: '2026-12-01T20:00' })).toBeUndefined();
    expect(nextRunOf(weekly, task(), 'Roma', now)).toBeNull();
  });

  it('keeps the stored run of an interval nobody changed', () => {
    const stored = task({
      ScheduleKind: 'every',
      EveryMinutes: 1440,
      NextRunAt: '2026-12-13T07:00:00Z',
    });
    const form = readSchedule(stored);
    expect(nextRunOf(form, stored, ROME, now)?.toISOString()).toBe('2026-12-13T07:00:00.000Z');
    expect(nextRunOf({ ...form, everyMinutes: '60' }, stored, ROME, now)?.toISOString()).toBe(
      '2026-12-12T15:00:00.000Z',
    );
  });

  it('skips a day whose clocks jump over the hour, as the server does', () => {
    const eve = new Date('2027-03-27T12:00:00Z');
    const at = (cron: string) =>
      nextRunOf(readSchedule(task({ CronExpr: cron })), task(), ROME, eve)?.toISOString();
    expect(at('30 2 * * *')).toBe('2027-03-29T00:30:00.000Z');
    expect(at('30 2 * * 0')).toBe('2027-04-04T00:30:00.000Z');
  });
});

describe('a zone that is not the browser’s', () => {
  it.each(['2026-03-29T00:30:00.000Z', '2026-03-29T01:30:00.000Z', '2026-07-01T10:00:00.000Z'])(
    'converts %s both ways, around a daylight-saving change too',
    (iso) => {
      expect(instantOf(wallTimeIn(new Date(iso), ROME), ROME).toISOString()).toBe(iso);
    },
  );

  it('knows a name that is not a zone', () => {
    expect(zoneIsValid('')).toBe(false);
    expect(zoneIsValid('Roma')).toBe(false);
  });
});

describe('a schedule in words', () => {
  it.each([
    ['0 3 * * 0', 'Ogni domenica alle 03:00', 'Every Sunday at 03:00'],
    ['0 18 * * *', 'Ogni giorno alle 18:00', 'Every day at 18:00'],
    ['30 7 * * 1-5', 'Dal lunedì al venerdì alle 07:30', 'Monday to Friday at 07:30'],
  ])('%s', (cron, italian, english) => {
    const form = readSchedule(task({ CronExpr: cron }));
    expect(scheduleWords(form, 'it', i18n.getFixedT('it'))).toBe(italian);
    expect(scheduleWords(form, 'en', i18n.getFixedT('en'))).toBe(english);
  });

  it('says an interval, a one-shot and a custom cron, and shows what it cannot read', () => {
    const t = i18n.getFixedT('it');
    const form = readSchedule(task({ ScheduleKind: 'every', EveryMinutes: 5 }));
    const custom = (cron: string) => scheduleWords({ ...form, preset: 'custom', cron }, 'it', t);
    expect(scheduleWords(form, 'it', t)).toBe('Ogni 5 minuti');
    expect(scheduleWords({ ...form, preset: 'once' }, 'it', t)).toBe('Una volta');
    expect(custom('0 3 1 1 *')).toContain('03:00');
    expect(custom('boh')).toBe('boh');
  });

  it('writes a run on the task’s clock, and nothing for the zero time', () => {
    expect(runWords('2026-12-13T02:00:00Z', ROME, 'it')).toMatch(/13 dic.*03:00/);
    expect(runWords(ZERO, ROME, 'it')).toBe('');
    expect(runWords('', ROME, 'it')).toBe('');
  });
});

describe('the payload an edit writes', () => {
  const stored = { goal: 'Tidy', keep_results: true, title: 'Vecchio' };

  it('keeps every key the dialog does not own', () => {
    expect(editedPayload('agent_job', stored, 'Nuovo', 'Tidy my memory')).toEqual({
      goal: 'Tidy my memory',
      keep_results: true,
      title: 'Nuovo',
    });
  });

  it('keeps a blanked text, drops a blanked title, and leaves other kinds alone', () => {
    expect(editedPayload('agent_job', stored, ' ', ' ')).toEqual({
      goal: 'Tidy',
      keep_results: true,
    });
    expect(editedPayload('reminder', undefined, '', 'Chiama')).toEqual({ text: 'Chiama' });
    expect(editedPayload('pim_watch', { account: 'x' }, 'a', 'b')).toBeUndefined();
  });

  it('reads a title only when it is one', () => {
    expect(payloadTitle({ title: ' Riordino ' })).toBe('Riordino');
    expect(payloadTitle({ title: 3 })).toBe('');
    expect(payloadTitle(null)).toBe('');
  });
});
