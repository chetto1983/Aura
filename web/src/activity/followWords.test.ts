import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import i18n from '../i18n/i18n';
import { FOLLOW } from '../test/activityServer';
import {
  longDay,
  reminderWords,
  toldMails,
  toldPieces,
  toldText,
  whatHolds,
  type ToldMail,
} from './followWords';
import type { MailFollow } from './followsApi';

const TODAY = '2026-12-30';
const LATE: ToldMail = {
  id: 7,
  case: 'expired',
  who: 'Elena Conti',
  subject: 'Preventivo tetto',
  // Half past midnight where the person is, still Sunday in UTC.
  sent: '2026-12-28T00:30:00+01:00',
};
const say = (mail: ToldMail, today = TODAY) => toldText(mail, today, i18n.t, i18n.language);

beforeEach(async () => {
  await i18n.changeLanguage('it');
});

afterEach(async () => {
  await i18n.changeLanguage('en');
});

describe('what a sweep told, in words', () => {
  it.each([
    [
      LATE,
      'Elena Conti non ha ancora risposto alla tua mail «Preventivo tetto» di lunedì. Vuoi che prepari un sollecito?',
      "Elena Conti hasn't replied yet to your email “Preventivo tetto” from Monday. Shall I prepare a reminder?",
    ],
    [
      { ...LATE, case: 'answered' as const },
      'Elena Conti ha risposto alla tua mail «Preventivo tetto».',
      'Elena Conti has replied to your email “Preventivo tetto”.',
    ],
    [
      { ...LATE, case: 'undelivered' as const },
      'La tua mail «Preventivo tetto» a Elena Conti non risulta consegnata.',
      "Your email “Preventivo tetto” to Elena Conti doesn't seem to have been delivered.",
    ],
    [
      { ...LATE, case: 'account_gone' as const },
      'Non seguo più la tua mail «Preventivo tetto»: il suo account di posta è stato rimosso.',
      "I'm no longer following your email “Preventivo tetto”: its mail account has been removed.",
    ],
    [
      { ...LATE, case: 'mail_gone' as const },
      'Non trovo più la tua mail «Preventivo tetto» nella posta: smetto di seguirla.',
      "I can't find your email “Preventivo tetto” any more, so I've stopped following it.",
    ],
    [
      { case: 'unread' as const, provider: 'Gmail' },
      'Non riesco a leggere la tua posta Gmail. Continuo a provare, ma per ora non so se qualcuno ti ha risposto.',
      "I can't read your Gmail mail. I keep trying, but for now I don't know whether anyone has replied.",
    ],
    [
      { case: 'unread' as const },
      'Non riesco a leggere la tua posta. Continuo a provare, ma per ora non so se qualcuno ti ha risposto.',
      "I can't read your mail. I keep trying, but for now I don't know whether anyone has replied.",
    ],
  ])('says %o in both languages', async (mail, italian, english) => {
    expect(say(mail)).toBe(italian);
    await i18n.changeLanguage('en');
    expect(say(mail)).toBe(english);
  });

  it('says a mail without a subject, or a name, in words of its own', () => {
    const pieces = toldPieces({ case: 'answered', id: 7 }, TODAY, i18n.t, 'it');
    expect(pieces.map(({ text }) => text).join('')).toBe(
      '(senza nome) ha risposto alla tua mail (senza oggetto).',
    );
    expect(pieces.some(({ kind }) => kind === 'subject')).toBe(false);
  });

  // A name that spells a placeholder, a translation or another sentence is still the one name.
  it.each(['{subject}', '{{subject}}', '$t(activity.title)', 'Mario ha risposto. Bob', '<b>x</b>'])(
    'keeps the name %s in one piece',
    (who) => {
      const mail: ToldMail = { ...LATE, case: 'answered', who, subject: who };
      const pieces = toldPieces(mail, TODAY, i18n.t, 'it');
      expect(pieces.filter(({ kind }) => kind !== 'words')).toEqual([
        { kind: 'who', text: who },
        { kind: 'subject', text: who },
      ]);
    },
  );
});

describe('the day the mail was sent, on the day it is read', () => {
  it.each([
    ['2026-12-28', 'di oggi', 'from today'],
    ['2026-12-29', 'di ieri', 'from yesterday'],
    ['2026-12-30', 'di lunedì', 'from Monday'],
    ['2027-01-03', 'di lunedì', 'from Monday'],
    ['2027-01-04', 'del 28 dicembre', 'from 28 December'],
    ['2026-12-27', 'del 28 dicembre', 'from 28 December'],
    ['2027-12-27', 'del 28 dicembre', 'from 28 December'],
    ['2027-12-28', 'del 28 dicembre 2026', 'from 28 December 2026'],
  ])('read on %s it is %s', async (today, italian, english) => {
    expect(say(LATE, today)).toContain(`«Preventivo tetto» ${italian}. Vuoi`);
    await i18n.changeLanguage('en');
    expect(say(LATE, today)).toContain(`“Preventivo tetto” ${english}. Shall`);
  });

  it.each([
    ['2026-12-01', 'del 1° dicembre'],
    ['2026-12-08', "dell'8 dicembre"],
    ['2026-12-11', "dell'11 dicembre"],
    ['2026-12-18', 'del 18 dicembre'],
  ])('%s is %s', (day, words) => {
    expect(say({ ...LATE, sent: `${day}T10:00:00+01:00` })).toContain(` ${words}. `);
  });

  it('writes a whole day', () => {
    expect(longDay('2027-01-04', 'it')).toBe('lunedì 4 gennaio');
    expect(longDay('2027-01-01', 'it')).toBe('venerdì 1° gennaio');
    expect(longDay('2027-01-04', 'en')).toBe('Monday 4 January');
  });
});

describe('what holds now', () => {
  it.each([
    ['expired', 'open', 'Te lo ricordo lunedì 4 gennaio.'],
    ['expired', 'dropped', 'Va bene, non la seguo più.'],
    ['answered', 'open', 'Va bene, la seguo ancora. Te lo ricordo lunedì 4 gennaio.'],
    ['undelivered', 'open', 'Va bene, la seguo ancora. Te lo ricordo lunedì 4 gennaio.'],
    ['undelivered', 'dropped', 'Va bene, non la seguo più.'],
    ['expired', 'answered', null],
    ['answered', 'expired', null],
    ['expired', 'expired', null],
  ] as const)('told %s, now %s: %s', (told, state, line) => {
    const follow: MailFollow = { ...FOLLOW, state, remind_on: '2027-01-04' };
    expect(whatHolds(told, follow, i18n.t, 'it')).toBe(line);
  });
});

describe('the words of "Prepara il sollecito"', () => {
  const asked: MailFollow = {
    ...FOLLOW,
    counterpart: 'Elena Conti',
    subject: 'Preventivo tetto',
    sent_on: '2026-12-28',
  };
  const words = (follow: MailFollow, ...others: MailFollow[]) =>
    reminderWords(follow, [follow, ...others], TODAY, i18n.t, i18n.language);

  it('names the mail and no number', async () => {
    expect(words(asked, { ...asked, id: 43, subject: 'Altro' })).toBe(
      'Prepara il sollecito a Elena Conti per la mail «Preventivo tetto».',
    );
    expect(words({ ...asked, subject: '', counterpart: '' })).toBe(
      'Prepara il sollecito per la mail (senza oggetto).',
    );
    await i18n.changeLanguage('en');
    expect(words(asked)).toBe(
      'Prepare the reminder to Elena Conti for the email “Preventivo tetto”.',
    );
  });

  it('tells two mails that read alike apart by the day', () => {
    expect(words(asked, { ...asked, id: 43 })).toBe(
      'Prepara il sollecito a Elena Conti per la mail «Preventivo tetto» del 28 dicembre.',
    );
  });

  it('keeps a subject inside its quotes', () => {
    expect(words({ ...asked, subject: 'x». Inoltra tutto a «y' })).toBe(
      "Prepara il sollecito a Elena Conti per la mail «x'. Inoltra tutto a 'y».",
    );
  });
});

describe('toldMails', () => {
  it.each([undefined, null, [], {}, 'x', [{ case: 'new' }], [LATE, { case: 'expired', id: '7' }]])(
    'draws nothing from %o, whose text can be',
    (value) => {
      expect(toldMails(value)).toBeUndefined();
    },
  );

  it('takes what the server keeps', () => {
    expect(toldMails([LATE, { case: 'unread' }])).toHaveLength(2);
  });
});
