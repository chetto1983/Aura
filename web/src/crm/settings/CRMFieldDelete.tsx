import { useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { CRMEntity } from '../crmApi';
import { crmErrorText } from '../crmModel';
import { deleteCRMField, type CRMField } from './settingsApi';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

/** Deletes a custom field after one confirmation naming it. Relaticle refuses a shown field that
 * records still hold a value for, and says so: the refusal stays in the confirmation. */
export function CRMFieldDelete({
  entity,
  field,
  onDeleted,
}: {
  readonly entity: CRMEntity;
  readonly field: CRMField;
  readonly onDeleted: () => Promise<unknown>;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const remove = useMutation({
    mutationFn: () => deleteCRMField(entity, field.id),
    onSuccess: async () => {
      setOpen(false);
      await onDeleted();
    },
  });
  return (
    <ConfirmDialog
      role="alertdialog"
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) remove.reset();
      }}
      trigger={
        <Button
          type="button"
          size="icon"
          variant="ghost"
          className="text-danger"
          aria-label={t('crm.fields.delete.action', { name: field.name })}
        >
          <Trash2 aria-hidden="true" />
        </Button>
      }
      title={t('crm.fields.delete.title', { name: field.name })}
      description={t('crm.fields.delete.body')}
      cancelLabel={t('crm.fields.delete.cancel')}
      confirmLabel={t('crm.fields.delete.confirm')}
      confirmPending={remove.isPending}
      onConfirm={() => {
        remove.mutate();
      }}
    >
      {remove.isError && (
        <p role="alert" className="text-sm text-danger">
          {crmErrorText(remove.error, t)}
        </p>
      )}
    </ConfirmDialog>
  );
}
