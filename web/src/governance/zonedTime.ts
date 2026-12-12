// zonedTime.ts converts between an instant and the wall clock of a task's own time zone, which may
// not be the browser's. Intl knows the offsets; nothing here keeps a table of them.

export interface WallTime {
  readonly year: number;
  readonly month: number;
  readonly day: number;
  readonly hour: number;
  readonly minute: number;
}

export function zoneIsValid(timeZone: string): boolean {
  try {
    new Intl.DateTimeFormat('en', { timeZone });
    return timeZone !== '';
  } catch {
    return false;
  }
}

export function wallTimeIn(instant: Date, timeZone: string): WallTime {
  const parts = new Intl.DateTimeFormat('en-GB', {
    timeZone,
    year: 'numeric',
    month: 'numeric',
    day: 'numeric',
    hour: 'numeric',
    minute: 'numeric',
    hourCycle: 'h23',
  }).formatToParts(instant);
  const read = (type: Intl.DateTimeFormatPartTypes) =>
    Number(parts.find((part) => part.type === type)?.value);
  return {
    year: read('year'),
    month: read('month'),
    day: read('day'),
    hour: read('hour'),
    minute: read('minute'),
  };
}

function asUTC(wall: WallTime): number {
  return Date.UTC(wall.year, wall.month - 1, wall.day, wall.hour, wall.minute);
}

// instantOf answers the instant at which the zone's clock reads wall. The offset is looked up
// twice because the first guess can fall on the other side of a daylight-saving change.
export function instantOf(wall: WallTime, timeZone: string): Date {
  const target = asUTC(wall);
  let guess = target;
  for (let pass = 0; pass < 2; pass += 1) {
    guess += target - asUTC(wallTimeIn(new Date(guess), timeZone));
  }
  return new Date(guess);
}
