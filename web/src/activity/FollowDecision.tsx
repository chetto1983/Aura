import { useContext } from 'react';
import { useTranslation } from 'react-i18next';
import { Entry } from './ActivityParts';
import { followSubject, TONE_LED } from './activityWords';
import { FollowChoices, type FollowChoicesProps } from './FollowParts';
import { reminderWords, thisDay } from './followWords';
import { PrepareReminderContext } from './prepareReminderContext';

/** An expired follow-up in Da decidere, with the choices Telegram's notice offers. */
export function FollowDecision({
  follow,
  all,
  conversationTitle,
  ...choices
}: Pick<FollowChoicesProps, 'follow' | 'all' | 'busy' | 'answer' | 'gone'> & {
  readonly conversationTitle: string;
}) {
  const { t, i18n } = useTranslation();
  const prepareReminder = useContext(PrepareReminderContext);
  const who = { subject: followSubject(follow, t), counterpart: follow.counterpart };
  return (
    <Entry
      led={TONE_LED.attention}
      title={
        follow.counterpart === ''
          ? t('activity.follow.silentNobody', who)
          : t('activity.follow.silent', who)
      }
      clampTitle
      line={conversationTitle}
      {...(follow.conversation_id === null ? {} : { conversationId: follow.conversation_id })}
    >
      <FollowChoices
        follow={follow}
        all={all}
        {...choices}
        prepare={(now) => {
          prepareReminder(
            now.conversation_id,
            reminderWords(now, all, true, thisDay(), t, i18n.language),
          );
        }}
      />
    </Entry>
  );
}
