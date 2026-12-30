import { useTranslation } from 'react-i18next';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

/** The question before a whole filter goes to the trash: more papers than the person has seen. */
export function TrashConfirmDialog({
  open,
  count,
  onCancel,
  onConfirm,
}: {
  readonly open: boolean;
  readonly count: number;
  readonly onCancel: () => void;
  readonly onConfirm: () => void;
}) {
  const { t } = useTranslation();
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onCancel();
      }}
      title={t('documents.trash.askTitle', { count })}
      description={t('documents.trash.askBody')}
      cancelLabel={t('documents.bulk.cancel')}
      confirmLabel={t('documents.trash.moveToTrashShort')}
      onConfirm={onConfirm}
    />
  );
}
