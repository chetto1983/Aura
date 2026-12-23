import { useContext, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Entry } from './ActivityParts';
import { followSubject, TONE_LED } from './activityWords';
import { FollowChoices } from './FollowParts';
import { reminderSentence, type FollowAnswer, type MailFollow } from './followsApi';
import { PrepareReminderContext } from './prepareReminderContext';
import { useMailFollows } from './useFollows';

/** An expired follow-up in Da decidere, with the choices Telegram's notice offers. */
export function FollowDecision({
  follow,
  all,
  conversationTitle,
  busy,
  answer,
}: {
  readonly follow: MailFollow;
  readonly all: readonly MailFollow[];
  readonly conversationTitle: string;
  readonly busy: boolean;
  readonly answer: (id: number, action: FollowAnswer) => void;
}) {
  const { t } = useTranslation();
  const prepareReminder = useContext(PrepareReminderContext);
  const { refetch } = useMailFollows();
  const [preparing, setPreparing] = useState(false);
  const prepare = async () => {
    setPreparing(true);
    // The list may be a minute old, and its conversation deleted since.
    const { data } = await refetch();
    const now = data?.find((other) => other.id === follow.id) ?? follow;
    setPreparing(false);
    prepareReminder(now.conversation_id, reminderSentence(follow.id));
  };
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
      {...(follow.conversation_id === null
        ? {}
        : { href: `/c/${encodeURIComponent(follow.conversation_id)}` })}
    >
      <FollowChoices
        follow={follow}
        all={all}
        disabled={busy || preparing}
        choices={[
          {
            label: t('activity.follow.prepare'),
            press: () => {
              void prepare();
            },
          },
          {
            label: t('activity.follow.drop'),
            press: () => {
              answer(follow.id, 'drop');
            },
          },
          {
            label: t('activity.follow.later'),
            press: () => {
              answer(follow.id, 'later');
            },
          },
        ]}
      />
    </Entry>
  );
}
