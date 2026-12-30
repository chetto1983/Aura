import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { Entry, Section } from './ActivityParts';
import { dayOf, followSubject, TONE_LED, type RowTone } from './activityWords';
import { FollowChoices, FollowFailure } from './FollowParts';
import type { MailFollow } from './followsApi';
import { useAnswerFollow, useMailFollows } from './useFollows';

// Aura aspetta: the conversations Aura still watches, the soonest deadline first, then those
// answered or come back undelivered of late. An expired one waits for a choice, in Da decidere.

const TONES: Readonly<Partial<Record<MailFollow['state'], RowTone>>> = {
  answered: 'ok',
  undelivered: 'failed',
};

/** How long an answered or undelivered one stays. */
const SETTLED_MS = 3 * 86_400_000;

function waiting(follows: readonly MailFollow[], readAt: number): readonly MailFollow[] {
  const open = follows
    .filter((follow) => follow.state === 'open')
    .sort((a, b) => a.deadline.localeCompare(b.deadline));
  const settled = follows
    .filter((follow) => follow.state === 'answered' || follow.state === 'undelivered')
    .filter((follow) => readAt - Date.parse(follow.changed_at) < SETTLED_MS)
    .sort((a, b) => b.changed_at.localeCompare(a.changed_at));
  return [...open, ...settled];
}

function statusOf(follow: MailFollow, t: TFunction, timeZone: string, language: string): string {
  if (follow.state === 'answered') return t('activity.follow.answered');
  if (follow.state === 'undelivered') return t('activity.follow.undelivered');
  return t('activity.follow.by', { day: dayOf(follow.deadline, timeZone, language) });
}

export function WaitingSection({ timeZone }: { readonly timeZone: string }) {
  const { t, i18n } = useTranslation();
  const { data, isError, dataUpdatedAt } = useMailFollows();
  const rows = waiting(data ?? [], dataUpdatedAt);
  const nothing = rows.length === 0 && !isError;
  const { answer, gone, pending, failure } = useAnswerFollow(dataUpdatedAt, nothing);
  if (nothing && failure === null) return null;
  return (
    <Section heading={t('activity.waiting')}>
      {isError ? (
        <p role="alert" className="pb-1 text-[0.8125rem] text-danger">
          {t('activity.follow.readError')}
        </p>
      ) : null}
      <FollowFailure failure={failure} />
      <ul>
        {rows.map((follow) => (
          <Entry
            key={follow.id}
            led={TONE_LED[TONES[follow.state] ?? 'neutral']}
            title={followSubject(follow, t)}
            clampTitle
            clampLine
            // A report may be about another recipient than the first: an undelivered mail names
            // nobody, as its message does when it cannot tell.
            line={[
              statusOf(follow, t, timeZone, i18n.language),
              follow.state === 'undelivered' ? '' : follow.counterpart,
            ]
              .filter((part) => part !== '')
              .join(' · ')}
            {...(follow.conversation_id === null ? {} : { conversationId: follow.conversation_id })}
          >
            <FollowChoices
              follow={follow}
              all={rows}
              busy={pending.includes(follow.id)}
              answer={answer}
              gone={gone}
            />
          </Entry>
        ))}
      </ul>
    </Section>
  );
}
