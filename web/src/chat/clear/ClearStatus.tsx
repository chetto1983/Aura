import { useTranslation } from 'react-i18next';
import { CommandRefusal } from '../composer/CommandRefusal';
import type { ClearFailure } from './useThreadClear';

export interface ClearStatusProps {
  readonly done: boolean;
  readonly failure: ClearFailure | undefined;
  readonly onDismiss: () => void;
}

/** What `/clear` says beside the box: why it did not happen, or, to a screen reader, that it did. The
 * region is always there, since one that arrives with its words is often not read. */
export function ClearStatus({ done, failure, onDismiss }: ClearStatusProps) {
  const { t } = useTranslation();
  return (
    <>
      <p role="status" className="sr-only">
        {done ? t('chat.clear.line') : ''}
      </p>
      {failure === undefined ? null : (
        <CommandRefusal reason={t(`chat.clear.${failure}`)} onDismiss={onDismiss} />
      )}
    </>
  );
}
