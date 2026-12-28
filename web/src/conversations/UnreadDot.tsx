import { useTranslation } from 'react-i18next';
import { Dot } from '@/components/Dot';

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
      <Dot testId="unread-dot" className={className} />
      <span id={id} className="sr-only">
        {t('conversations.unread')}
      </span>
    </>
  );
}
