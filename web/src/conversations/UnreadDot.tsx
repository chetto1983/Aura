import { useTranslation } from 'react-i18next';

/**
 * Marks what holds an answer or a result the person has not looked at. Its button has a name of its
 * own, so a screen reader reads the word from the element `id`, which the button names as its
 * description.
 */
export function UnreadDot({
  id,
  className = '',
}: {
  readonly id: string;
  readonly className?: string;
}) {
  const { t } = useTranslation();
  return (
    <>
      <span
        aria-hidden="true"
        data-testid="unread-dot"
        className={`size-[8px] shrink-0 rounded-full bg-accent-text ${className}`}
      />
      <span id={id} className="sr-only">
        {t('conversations.unread')}
      </span>
    </>
  );
}
