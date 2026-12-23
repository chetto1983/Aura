import type { TFunction } from 'i18next';
import { useTranslation } from 'react-i18next';
import { followSubject } from './activityWords';
import type { MailFollow } from './followsApi';
import type { AnswerFailure } from './useFollows';
import { Button } from '@/components/ui/button';

// What Da decidere's and Aura aspetta's follow-up rows share.

/** The mail a button acts on: its subject and sender, and its number when another row shares both. */
function mailName(follow: MailFollow, all: readonly MailFollow[], t: TFunction): string {
  const name = [followSubject(follow, t), follow.counterpart]
    .filter((part) => part !== '')
    .join(', ');
  const shared = all.some(
    (other) =>
      other.id !== follow.id &&
      other.subject === follow.subject &&
      other.counterpart === follow.counterpart,
  );
  return shared ? `${name} (n. ${String(follow.id)})` : name;
}

export interface FollowChoice {
  readonly label: string;
  readonly press: () => void;
}

export function FollowChoices({
  follow,
  all,
  choices,
  disabled,
}: {
  readonly follow: MailFollow;
  /** The rows listed beside this one. */
  readonly all: readonly MailFollow[];
  readonly choices: readonly FollowChoice[];
  readonly disabled: boolean;
}) {
  const { t } = useTranslation();
  const mail = mailName(follow, all, t);
  return (
    <div data-row-actions className="flex flex-wrap gap-1 pt-1">
      {choices.map((choice) => (
        <Button
          key={choice.label}
          type="button"
          variant="outline"
          size="sm"
          aria-label={t('activity.follow.choiceAria', { choice: choice.label, mail })}
          disabled={disabled}
          onClick={choice.press}
          className="text-[0.8125rem]"
        >
          {choice.label}
        </Button>
      ))}
    </div>
  );
}

export function FollowFailure({ failure }: { readonly failure: AnswerFailure | null }) {
  const { t } = useTranslation();
  return failure === null ? null : (
    <p role="alert" className="pb-1 text-[0.8125rem] text-danger">
      {failure === 'gone' ? t('activity.follow.gone') : t('activity.follow.saveError')}
    </p>
  );
}
