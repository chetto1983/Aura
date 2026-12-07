import { describe, expect, it } from 'vitest';
import type { CRMSchema } from './crmApi';
import { dayIn, doneOption, dueGroup, mineFilter } from './myTasks';

describe('my tasks', () => {
  it('finds the done status by the name Relaticle gives it, in any of its languages', () => {
    const status = (label: string): CRMSchema => ({
      custom_fields: {
        status: {
          name: 'Stato',
          type: 'select',
          options: [
            { id: 'todo', label: 'Da fare' },
            { id: 'end', label },
          ],
        },
      },
    });
    expect(doneOption(status('Completata'))).toBe('end');
    expect(doneOption(status('Done'))).toBe('end');
    expect(doneOption(status('Terminé'))).toBe('end');
    expect(doneOption(status('Chiusa'))).toBeNull();
    expect(doneOption({ custom_fields: {} })).toBeNull();
    expect(doneOption(undefined)).toBeNull();
  });

  it('asks Relaticle for the tasks assigned to the reader, less the done ones', () => {
    expect(mineFilter('end')).toEqual({
      assigned_to_me: { $eq: true },
      custom_fields: { status: { $not_in: ['end'] } },
    });
    expect(mineFilter(null)).toEqual({ assigned_to_me: { $eq: true } });
  });

  it("reads today in the person's own time zone", () => {
    const late = new Date('2026-12-06T23:30:00Z');
    expect(dayIn('UTC', late)).toBe('2026-12-06');
    expect(dayIn('Europe/Rome', late)).toBe('2026-12-07');
    expect(dayIn('America/Los_Angeles', new Date('2026-12-07T05:00:00Z'))).toBe('2026-12-06');
  });

  it("groups a due day against today, with Relaticle's seven-day week", () => {
    const today = '2026-12-06';
    expect(dueGroup('2026-12-05T00:00:00.000000Z', today)).toBe('overdue');
    expect(dueGroup('2026-12-06T00:00:00.000000Z', today)).toBe('today');
    expect(dueGroup('2026-12-07T00:00:00.000000Z', today)).toBe('week');
    expect(dueGroup('2026-12-12T00:00:00.000000Z', today)).toBe('week');
    expect(dueGroup('2026-12-13T00:00:00.000000Z', today)).toBe('later');
    expect(dueGroup('2027-01-02T00:00:00.000000Z', '2026-12-31')).toBe('week');
    expect(dueGroup(null, today)).toBe('none');
    expect(dueGroup('', today)).toBe('none');
    expect(dueGroup(undefined, today)).toBe('none');
  });
});
