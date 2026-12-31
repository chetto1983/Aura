import { useContext, useLayoutEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { useAuiState } from '@assistant-ui/react';
import { focusIsLost } from '../a11y/focusTrap';
import { FollowChoices, FollowFailure } from '../activity/FollowParts';
import type { FollowAnswer } from '../activity/followsApi';
import {
  reminderWords,
  thisDay,
  toldPieces,
  whatHolds,
  type ToldMail,
} from '../activity/followWords';
import { useAnswerFollow, useMailFollows } from '../activity/useFollows';
import { FollowChatContext, lastTold, type FollowChat } from './followedMail';
import { BUBBLE_CLASS } from './rehypeBubbles';
import { say } from './say';

/** What leaves the person something to choose. A mail that is gone is over with its sentence. */
const CHOSEN: readonly ToldMail['case'][] = ['expired', 'answered', 'undelivered'];

/** What a sweep of followed mail told, a bubble for each mail, with the choices that are still open. */
export function FollowedMails({
  told,
  note,
}: {
  readonly told: readonly ToldMail[];
  /** What Aura says when a channel could not tell the person too (useUndelivered). */
  readonly note: string | undefined;
}) {
  const chat = useContext(FollowChatContext);
  // A string, for the state to compare.
  const last = useAuiState((s) => lastTold(s.thread.messages, s.message.index).join(' ')).split(
    ' ',
  );
  return (
    // As the markdown it stands for: the actions beside the last bubble go by it (styles/talk.css).
    <div data-status="complete" className="flex flex-col gap-1">
      {told.map((mail, i) => (
        <div key={i} className={BUBBLE_CLASS}>
          <Sentence mail={mail} />
          {chat !== null &&
          mail.id !== undefined &&
          CHOSEN.includes(mail.case) &&
          last.includes(String(i)) ? (
            <Answers mail={mail} id={mail.id} chat={chat} />
          ) : null}
        </div>
      ))}
      {note === undefined ? null : <div className={BUBBLE_CLASS}>{note}</div>}
    </div>
  );
}

/** Other people's words are text whatever they hold, and turn no other word round. */
function Sentence({ mail }: { readonly mail: ToldMail }) {
  const { t, i18n } = useTranslation();
  return (
    <p>
      {toldPieces(mail, thisDay(), t, i18n.language).map(({ kind, text }, i) =>
        kind === 'words' ? (
          text
        ) : (
          <bdi key={i} className={kind === 'subject' ? 'font-bold' : undefined}>
            {text}
          </bdi>
        ),
      )}
    </p>
  );
}

/** Under the last message about a mail: its choices while its state is what the message says, else what
 * holds since the choice, made here or elsewhere. Nothing while the state is not known: a list read before
 * the message came holds the state it had before it. */
function Answers({
  mail,
  id,
  chat,
}: {
  readonly mail: ToldMail;
  readonly id: number;
  readonly chat: FollowChat;
}) {
  const { t, i18n } = useTranslation();
  const { data: all = [], dataUpdatedAt, isFetchedAfterMount } = useMailFollows();
  const { answer, gone, unread, pending, failure } = useAnswerFollow(dataUpdatedAt, false);
  const { own = false } = mail;
  const line = useRef<HTMLParagraphElement>(null);
  const answered = useRef(false);
  const follow = isFetchedAfterMount ? all.find((other) => other.id === id) : undefined;
  const holds = follow === undefined ? null : whatHolds(mail.case, follow, t, i18n.language);
  // The button that had the focus is gone with the choice.
  useLayoutEffect(() => {
    if (holds === null || !answered.current) return;
    answered.current = false;
    if (focusIsLost()) line.current?.focus();
  }, [holds]);
  if (follow === undefined) return <FollowFailure failure={failure} />;
  if (holds !== null) {
    return (
      <p ref={line} tabIndex={-1} className="text-[0.9375rem] text-text-muted outline-none">
        {holds}
      </p>
    );
  }
  return (
    <>
      {follow.state === mail.case ? (
        <FollowChoices
          follow={follow}
          all={all}
          look="message"
          own={own}
          busy={pending.includes(id)}
          locked={chat.locked}
          page={mail.open}
          answer={(row: number, action: FollowAnswer) => {
            answered.current = true;
            answer(row, action);
          }}
          gone={gone}
          unread={unread}
          prepare={(now) => {
            say(chat.threadId, reminderWords(now, all, own, thisDay(), t, i18n.language));
          }}
        />
      ) : null}
      <FollowFailure failure={failure} />
    </>
  );
}
