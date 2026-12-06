import { useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { deleteCRMRecord, updateCRMRecord, type CRMEntity, type CRMOption } from './crmApi';
import { runEach } from './crmBulk';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { Select } from '@/components/ui/select';

interface Props {
  readonly entity: CRMEntity;
  /** The records picked, by id, with their names. */
  readonly picked: ReadonlyMap<string, string>;
  /** The deals' stages, which "Sposta in fase" offers; none on other lists. */
  readonly stages: readonly CRMOption[];
  readonly onClear: () => void;
  /** The records a run changed: they leave the selection. */
  readonly onDone: (succeeded: readonly string[]) => void;
}

/** Atomic CRM's bulk bar over a list's selection: delete, or move deals to a stage, one record
 * after the other, saying how far it has come; a stop ends it before the next record, and the
 * records that failed are named. */
export function CRMBulkBar({ entity, picked, stages, onClear, onDone }: Props) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null);
  const [note, setNote] = useState('');
  const [confirming, setConfirming] = useState(false);
  const stop = useRef(false);

  // Leaving the list stops the run: nothing would show it.
  useEffect(
    () => () => {
      stop.current = true;
    },
    [],
  );

  async function run(act: (id: string) => Promise<unknown>) {
    const ids = [...picked.keys()];
    stop.current = false;
    setNote('');
    setProgress({ done: 0, total: ids.length });
    const result = await runEach(
      ids,
      act,
      () => stop.current,
      (done) => {
        setProgress({ done, total: ids.length });
      },
    );
    setProgress(null);
    void client.invalidateQueries({ queryKey: ['crm'] });
    onDone(result.succeeded);
    const notes = [
      result.stopped
        ? t('crm.bulk.stopped', {
            done: result.succeeded.length + result.failed.length,
            total: ids.length,
          })
        : '',
      result.failed.length > 0
        ? t('crm.bulk.failed', {
            names: result.failed.map((failure) => picked.get(failure.id) ?? failure.id).join(', '),
          })
        : '',
    ];
    setNote(notes.filter((line) => line !== '').join(' '));
  }

  return (
    <div
      role="region"
      aria-label={t('crm.bulk.picked', { count: picked.size })}
      className="flex flex-wrap items-center gap-2 border-b border-border bg-surface-2 px-3 py-1.5 text-sm"
    >
      <span className="font-medium text-text">{t('crm.bulk.picked', { count: picked.size })}</span>
      {progress !== null ? (
        <>
          <span role="status" className="text-text-muted">
            {t('crm.bulk.progress', progress)}
          </span>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => {
              stop.current = true;
            }}
          >
            {t('crm.bulk.stop')}
          </Button>
        </>
      ) : (
        <>
          {entity === 'opportunities' && stages.length > 0 && (
            <Select
              size="sm"
              aria-label={t('crm.bulk.move')}
              placeholder={t('crm.bulk.move')}
              className="w-48"
              value=""
              options={stages.map((stage) => ({ value: stage.id, label: stage.label }))}
              onValueChange={(stage) => {
                void run((id) =>
                  updateCRMRecord('opportunities', id, { custom_fields: { stage } }),
                );
              }}
            />
          )}
          <ConfirmDialog
            open={confirming}
            onOpenChange={setConfirming}
            trigger={
              <Button type="button" size="sm" variant="destructive">
                {t('crm.bulk.delete')}
              </Button>
            }
            title={t('crm.bulk.deleteTitle', { count: picked.size })}
            description={t('crm.bulk.deleteDescription')}
            cancelLabel={t('crm.bulk.cancel')}
            confirmLabel={t('crm.bulk.delete')}
            onConfirm={() => {
              setConfirming(false);
              void run((id) => deleteCRMRecord(entity, id));
            }}
          />
          <Button type="button" size="sm" variant="ghost" onClick={onClear}>
            {t('crm.bulk.clear')}
          </Button>
        </>
      )}
      {note !== '' && (
        <p role="alert" className="basis-full text-xs text-danger">
          {note}
        </p>
      )}
    </div>
  );
}
