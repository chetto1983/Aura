import { useTranslation } from 'react-i18next';

export interface CommandRefusalProps {
  readonly reason: string;
  readonly onDismiss: () => void;
}

/** Why a '/' command did not happen, until the person closes it. */
export function CommandRefusal({ reason, onDismiss }: CommandRefusalProps) {
  const { t } = useTranslation();
  return (
    <p
      role="alert"
      className="flex items-center gap-2 px-3 py-1 text-[0.75rem] text-warning sm:px-4"
    >
      {reason}
      <button
        type="button"
        onClick={onDismiss}
        className="inline-flex min-h-[44px] min-w-[44px] items-center justify-center underline underline-offset-2 hover:text-text focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
      >
        {t('chat.compaction.dismiss')}
      </button>
    </p>
  );
}
