import { useState, type MouseEvent } from 'react';
import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { mailAddress } from '../shell/useMailPage';
import { followSubject } from './activityWords';
import { twinsOf } from './followWords';
import type { FollowAnswer, MailFollow } from './followsApi';
import { useRereadFollows, type AnswerFailure } from './useFollows';
import { Button } from '@/components/ui/button';

// What Da decidere's and Aura aspetta's follow-up rows, and the messages about them in the chat, share.

/** The mail a button acts on: its subject and sender, and its number when another row shares both. */
function mailName(follow: MailFollow, all: readonly MailFollow[], t: TFunction): string {
  const name = [followSubject(follow, t), follow.counterpart]
    .filter((part) => part !== '')
    .join(', ');
  const alike = twinsOf(follow, all).some((twin) => twin.counterpart === follow.counterpart);
  return alike ? `${name} (n. ${String(follow.id)})` : name;
}

type Choice = 'open' | 'prepare' | FollowAnswer;

/** The choices each state leaves, the first one first. They are Telegram's (internal/mailfollow). */
const CHOICES: Readonly<Record<MailFollow['state'], readonly Choice[]>> = {
  open: ['drop'],
  expired: ['prepare', 'later', 'drop'],
  answered: ['open', 'continue'],
  undelivered: ['open', 'continue'],
  dropped: [],
};

/** A row's buttons are the panel's; a message's are pills, the first of them filled. What a button says
 * is dressed inside it: a button takes the font around it, over its own classes (atmosphere.css). */
const LOOKS = {
  row: { list: 'gap-1 pt-1', button: '', first: '', words: '', firstWords: '' },
  message: {
    list: 'gap-2',
    button:
      'h-auto max-w-full rounded-full border-border-strong px-4 whitespace-normal hover:bg-surface-2',
    first: 'border-accent bg-accent text-accent-text hover:bg-accent-pressed',
    words: 'text-[0.9375rem] font-normal',
    firstWords: 'text-[0.9375rem] font-semibold',
  },
};

export interface FollowChoicesProps {
  readonly follow: MailFollow;
  /** The follow-ups listed beside this one. */
  readonly all: readonly MailFollow[];
  readonly look?: keyof typeof LOOKS;
  /** false for a mail not known to be the person's: what is prepared is a message, not a reminder.
   * The panel's rows do not say, and are taken for theirs. */
  readonly own?: boolean;
  /** An answer of this one is on its way. */
  readonly busy: boolean;
  /** No reminder can be asked for now. */
  readonly locked?: boolean;
  /** The mail client's page of the message that arrived; without one there is no "Apri la mail". */
  readonly page?: string | undefined;
  readonly answer: (id: number, action: FollowAnswer) => void;
  /** Says the row is no longer there to act on. */
  readonly gone: () => void;
  /** Says whether the row could not be read again, where nothing else does. */
  readonly unread?: (failed: boolean) => void;
  /** Asks for the reminder of a follow-up read again just now, where one can be asked for. */
  readonly prepare?: (now: MailFollow) => void;
}

export function FollowChoices({
  follow,
  all,
  look = 'row',
  own = true,
  busy,
  locked = false,
  page,
  answer,
  gone,
  unread,
  prepare,
}: FollowChoicesProps) {
  const { t } = useTranslation();
  const reread = useRereadFollows();
  const [preparing, setPreparing] = useState(false);
  const { id } = follow;
  const askReminder = async () => {
    setPreparing(true);
    unread?.(false);
    let rows: readonly MailFollow[];
    try {
      // The list may be a minute old: the row moved on, or its conversation deleted since.
      rows = await reread();
    } catch {
      unread?.(true);
      return;
    } finally {
      setPreparing(false);
    }
    const now = rows.find((other) => other.id === id);
    if (now?.state === 'expired') prepare?.(now);
    else gone();
  };
  const press = (choice: Exclude<Choice, 'open'>) => (event: MouseEvent) => {
    // The second click of a double tap.
    if (event.detail > 1) return;
    if (choice === 'prepare') void askReminder();
    else answer(id, choice);
  };
  const mail = mailName(follow, all, t);
  const choices = CHOICES[follow.state].filter((choice) => choice !== 'open' || page !== undefined);
  const { list, button, first, words, firstWords } = LOOKS[look];
  return (
    <div data-row-actions className={`flex flex-wrap ${list}`}>
      {choices.map((choice, i) => {
        const label = t(
          choice === 'prepare' && !own
            ? 'activity.follow.prepareMessage'
            : `activity.follow.${choice}`,
        );
        const same = {
          variant: 'outline',
          size: 'sm',
          'aria-label': t('activity.follow.choiceAria', { choice: label, mail }),
          className: i === 0 ? `${button} ${first}` : button,
        } as const;
        const said = <span className={i === 0 ? firstWords : words}>{label}</span>;
        return choice === 'open' ? (
          <Button key={choice} asChild {...same}>
            <Link to={mailAddress(page ?? '')}>{said}</Link>
          </Button>
        ) : (
          <Button
            key={choice}
            type="button"
            {...same}
            disabled={busy || preparing || (locked && choice === 'prepare')}
            onClick={press(choice)}
          >
            {said}
          </Button>
        );
      })}
    </div>
  );
}

const FAILURES: Readonly<Record<AnswerFailure, string>> = {
  gone: 'activity.follow.gone',
  failed: 'activity.follow.saveError',
  unread: 'activity.follow.checkError',
};

export function FollowFailure({ failure }: { readonly failure: AnswerFailure | null }) {
  const { t } = useTranslation();
  return failure === null ? null : (
    <p role="alert" className="pb-1 text-[0.8125rem] text-danger">
      {t(FAILURES[failure])}
    </p>
  );
}
