import { useTranslation } from 'react-i18next';
import { useBlocker } from 'react-router';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

/** The question before the history takes away a file with unsaved edits: Back, or a tapped
 * notification for another conversation. Shown only while there are some: a save that ends takes
 * the question away and leaves the person where they are, because in the chat what was saved is an
 * attachment of the message being written. The preview's own close holds them by itself. */
export function UnsavedEditsQuestion() {
  const { t } = useTranslation();
  const blocker = useBlocker(true);

  return (
    <ConfirmDialog
      open={blocker.state === 'blocked'}
      onOpenChange={(open) => {
        if (!open && blocker.state === 'blocked') blocker.reset();
      }}
      title={t('documents.detail.unsavedTitle')}
      description={t('documents.detail.unsavedBody')}
      cancelLabel={t('documents.detail.stay')}
      confirmLabel={t('documents.detail.discard')}
      onConfirm={() => {
        if (blocker.state === 'blocked') blocker.proceed();
      }}
    />
  );
}
