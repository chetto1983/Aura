import { useEffect } from 'react';
import { useTranslation } from 'react-i18next';
import { useBlocker } from 'react-router';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

/** The question before the history takes away a file with unsaved edits: Back, or a tapped
 * notification for another conversation. The preview's own close holds them by itself. */
export function UnsavedEditsQuestion({ unsaved }: { readonly unsaved: boolean }) {
  const { t } = useTranslation();
  const blocker = useBlocker(unsaved);

  // A save that was on its way can end while the question is open: nothing is lost any more.
  useEffect(() => {
    if (blocker.state === 'blocked' && !unsaved) blocker.proceed();
  }, [blocker, unsaved]);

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
