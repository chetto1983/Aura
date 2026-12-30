import type { TFunction } from 'i18next';
import type { MailFollow } from './followsApi';

// A followed mail in Aura's words, for the chat and the panel. The name and the subject are other
// people's words: they are put in the sentence after it is translated, as text, and never read.

/** What a sweep told of a mail, as the server keeps it with the message (mailfollow.Told). */
export interface ToldMail {
  readonly id?: number;
  readonly case: ToldCase;
  /** The person is known to have sent the mail. */
  readonly own?: boolean | undefined;
  /** Absent from an undelivered mail that others may have received. */
  readonly who?: string | undefined;
  /** The mail had more than one recipient. */
  readonly several?: boolean | undefined;
  readonly subject?: string | undefined;
  /** When the mail that waits was sent, RFC 3339 in the person's zone. */
  readonly sent?: string;
  /** The mail client's page of the message that arrived, under its base path. */
  readonly open?: string;
  /** The unread account's, when it has a name people know. */
  readonly provider?: string;
}

const CASES = [
  'expired',
  'answered',
  'undelivered',
  'account_gone',
  'mail_gone',
  'unread',
  'unread_all',
] as const;
export type ToldCase = (typeof CASES)[number];

const TEXTS = ['who', 'subject', 'sent', 'open', 'provider'];

function isToldMail(value: unknown): value is ToldMail {
  if (typeof value !== 'object' || value === null) return false;
  const mail = value as Record<string, unknown>;
  return (
    CASES.some((known) => known === mail.case) &&
    (mail.id === undefined || typeof mail.id === 'number') &&
    (mail.own === undefined || typeof mail.own === 'boolean') &&
    (mail.several === undefined || typeof mail.several === 'boolean') &&
    TEXTS.every((key) => mail[key] === undefined || typeof mail[key] === 'string')
  );
}

/** What a message told, undefined when it carries nothing this cockpit can draw: its text can. */
export function toldMails(value: unknown): readonly ToldMail[] | undefined {
  return Array.isArray(value) && value.length > 0 && value.every(isToldMail) ? value : undefined;
}

/** The day it is now on this device, as every day of a chat is (moments.ts). */
export function thisDay(now = new Date()): string {
  return new Intl.DateTimeFormat('en-CA', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(now);
}

/** YYYY-MM-DD at noon, UTC: a day has no zone, and is written in none. */
const noon = (day: string) => new Date(`${day}T12:00:00Z`);

function write(day: string, language: string, style: Intl.DateTimeFormatOptions): string {
  // English writes the day before the month, as the panel does (dayOf).
  const locale = language === 'en' ? 'en-GB' : language;
  const written = new Intl.DateTimeFormat(locale, { ...style, timeZone: 'UTC' }).formatToParts(
    noon(day),
  );
  const first = language === 'it' && noon(day).getUTCDate() === 1;
  return (['weekday', 'day', 'month', 'year'] as const)
    .flatMap((type) => written.find((part) => part.type === type)?.value ?? [])
    .map((value) => (first && value === '1' ? '1°' : value))
    .join(' ');
}

/** "lunedì 4 gennaio", "Monday 4 January". */
export function longDay(day: string, language: string): string {
  return write(day, language, { weekday: 'long', day: 'numeric', month: 'long' });
}

/** "del 28 dicembre", with the year once that day has come round again. */
function dated(day: string, today: string, t: TFunction, language: string): string {
  const yearAgo = `${String(Number(today.slice(0, 4)) - 1)}${today.slice(4)}`;
  const date = write(day, language, {
    day: 'numeric',
    month: 'long',
    ...(day <= yearAgo ? { year: 'numeric' } : {}),
  });
  const elided = /-(08|11)$/.test(day);
  return t(elided ? 'activity.follow.told.dateElided' : 'activity.follow.told.date', { date });
}

/** When a mail was sent, as it is said on the day it is read: "di lunedì" is only ever the last one. */
function sentWhen(day: string, today: string, t: TFunction, language: string): string {
  const ago = Math.round((noon(today).getTime() - noon(day).getTime()) / 86_400_000);
  if (ago === 0) return t('activity.follow.told.today');
  if (ago === 1) return t('activity.follow.told.yesterday');
  if (ago > 1 && ago <= 6) {
    const weekday = write(day, language, { weekday: 'long' });
    return t('activity.follow.told.weekday', { weekday });
  }
  return dated(day, today, t, language);
}

/** A piece of a sentence: Aura's words, or a stranger's name or subject. */
export interface Piece {
  readonly kind: 'words' | 'who' | 'subject';
  readonly text: string;
}

/** Which sentence tells of a mail. One not known to be the person's is told in words that are true
 * whoever sent it. */
function sentenceOf({
  case: told,
  own = false,
  who,
  several,
  subject,
  provider,
}: ToldMail): string {
  if (told === 'expired') return own ? 'expired' : 'noWord';
  if (told === 'answered' && !own) return subject === undefined ? 'wroteBare' : 'wrote';
  if (told === 'undelivered' && who === undefined)
    return several ? 'undeliveredSome' : 'undeliveredUnnamed';
  if (told === 'unread' && provider === undefined) return 'unreadOne';
  return told === 'unread_all' ? 'unreadAll' : told;
}

/** The sentence about a mail, today, in pieces. A subject the mail does not have is Aura's words. */
export function toldPieces(
  mail: ToldMail,
  today: string,
  t: TFunction,
  language: string,
): readonly Piece[] {
  const { provider = '', sent = '' } = mail;
  const sentence = t(`activity.follow.told.${sentenceOf(mail)}`, {
    who: '{who}',
    subject: '{subject}',
    provider:
      provider && t(`activity.follow.told.provider.${provider}`, { defaultValue: provider }),
    when: sent === '' ? '' : sentWhen(sent.slice(0, 10), today, t, language),
  });
  return sentence.split(/(\{who\}|\{subject\})/).map((part): Piece => {
    if (part === '{who}') return { kind: 'who', text: mail.who ?? t('activity.follow.noName') };
    if (part !== '{subject}') return { kind: 'words', text: part };
    return mail.subject === undefined
      ? { kind: 'words', text: t('activity.follow.noSubjectWords') }
      : { kind: 'subject', text: mail.subject };
  });
}

/** The same sentence as plain text, where quotes do what the bold does. */
export function toldText(mail: ToldMail, today: string, t: TFunction, language: string): string {
  return toldPieces(mail, today, t, language)
    .map(({ kind, text }) =>
      kind === 'subject' ? t('activity.follow.quoted', { subject: text }) : text,
    )
    .join('');
}

/** What holds now for a mail a message told about, after a choice made anywhere: null when the state
 * does not say. */
export function whatHolds(
  told: ToldCase,
  follow: MailFollow,
  t: TFunction,
  language: string,
): string | null {
  if (follow.state === 'dropped') return t('activity.follow.told.dropped');
  if (follow.state !== 'open') return null;
  const day = longDay(follow.remind_on, language);
  return told === 'expired'
    ? t('activity.follow.told.remind', { day })
    : t('activity.follow.told.following', { day });
}

/** The others of `all` with this one's subject that may be taken for it: those still followed, and
 * those in its own state. */
export function twinsOf(follow: MailFollow, all: readonly MailFollow[]): readonly MailFollow[] {
  const states = ['open', 'expired', 'undelivered', follow.state];
  return all.filter(
    (other) =>
      other.id !== follow.id && other.subject === follow.subject && states.includes(other.state),
  );
}

/** Every mark that can close a quote, in any writing. */
const QUOTES = /[\p{Pi}\p{Pf}"＂„‚「」『』｢｣〝〞〟❝❞❮❯]/gu;

/** What the first button of a passed deadline says for the person: a reminder of a mail of their `own`,
 * else a message. The model reads it as theirs, so nobody is named, for a name is a stranger's text,
 * and the subject, which is one too, cannot close its quotes. The day tells two mails with it apart. */
export function reminderWords(
  follow: MailFollow,
  all: readonly MailFollow[],
  own: boolean,
  today: string,
  t: TFunction,
  language: string,
): string {
  const named =
    follow.subject === ''
      ? t('activity.follow.noSubjectWords')
      : t('activity.follow.quoted', { subject: follow.subject.replaceAll(QUOTES, "'") });
  const mail =
    twinsOf(follow, all).length > 0
      ? `${named} ${dated(follow.sent_on, today, t, language)}`
      : named;
  return t(own ? 'activity.follow.reminder' : 'activity.follow.message', { mail });
}
