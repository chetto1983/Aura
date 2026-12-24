import { useTranslation } from 'react-i18next';

// StopNotice — the Stop that did not go through, where the thread's other notices are: without it
// the thread would look stopped while Aura goes on.

const ACTION =
  'inline-flex min-h-[44px] items-center underline underline-offset-2 hover:text-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent';

interface StopNoticeProps {
  readonly failed: boolean;
  readonly onAgain: () => void;
  readonly onDismiss: () => void;
}

export function StopNotice({ failed, onAgain, onDismiss }: StopNoticeProps) {
  const { t } = useTranslation();
  if (!failed) return null;
  return (
    <p
      role="alert"
      className="flex flex-wrap items-center gap-x-3 px-3 text-[0.75rem] text-warning sm:px-4"
    >
      {t('chat.stop.failed')}
      <button type="button" onClick={onAgain} className={ACTION}>
        {t('chat.stop.again')}
      </button>
      <button type="button" onClick={onDismiss} className={ACTION}>
        {t('chat.stop.dismiss')}
      </button>
    </p>
  );
}
