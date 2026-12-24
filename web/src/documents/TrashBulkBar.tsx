import { useId } from 'react';
import { RotateCcw, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { trashError, type useTrashSelection } from './useTrashSelection';
import type { TrashedDocument } from './trashApi';
import { HttpError } from '@/api/json';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { Label } from '@/components/ui/label';

/** Above the trash's list: select all, what can be done to the selection, and emptying it, then
 * how the last run over many documents ended. */
export function TrashBulkBar({
  documents,
  selection,
  disabled,
  onStart,
}: {
  readonly documents: readonly TrashedDocument[];
  readonly selection: ReturnType<typeof useTrashSelection>;
  readonly disabled: boolean;
  /** A run is about to start: the page drops what an earlier single action left to say. */
  readonly onStart: () => void;
}) {
  const { t } = useTranslation();
  const selectAllId = useId();
  const { chosen, confirming, result, pending } = selection;
  const count = chosen.length;
  const run = (action: 'restore' | 'purge', targets: readonly TrashedDocument[]) => {
    onStart();
    selection.run({ action, targets });
  };
  return (
    <div className="mb-2 flex max-w-3xl flex-col gap-2">
      {documents.length > 0 && (
        <div
          className="flex flex-wrap items-center gap-2 rounded-xl border border-border bg-surface-2 px-3 py-1"
          aria-busy={pending}
        >
          <Label htmlFor={selectAllId} className="min-h-11 cursor-pointer font-normal">
            <Checkbox
              id={selectAllId}
              checked={count === documents.length ? true : count > 0 ? 'indeterminate' : false}
              disabled={disabled}
              onCheckedChange={selection.toggleAll}
              aria-label={t('documents.trash.selectAll')}
              className="data-[state=indeterminate]:bg-primary"
            />
            {count > 0 ? t('documents.bulk.selected', { count }) : t('documents.trash.selectAll')}
          </Label>
          {count > 0 && (
            <>
              <Button
                variant="outline"
                disabled={disabled}
                onClick={() => {
                  run('restore', chosen);
                }}
              >
                <RotateCcw aria-hidden className="size-4" />
                {t('documents.trash.restore')}
              </Button>
              <Button
                variant="ghost"
                className="text-danger"
                disabled={disabled}
                onClick={() => {
                  selection.askPurge(chosen);
                }}
              >
                <Trash2 aria-hidden className="size-4" />
                {t('documents.trash.purge')}
              </Button>
            </>
          )}
          <Button
            variant="ghost"
            className="ml-auto text-danger"
            disabled={disabled}
            onClick={() => {
              selection.askPurge(documents);
            }}
          >
            <Trash2 aria-hidden className="size-4" />
            {t('documents.trash.emptyAll')}
          </Button>
        </div>
      )}
      {pending && (
        <p role="status" className="text-sm text-text-muted">
          {t('documents.trash.working')}
        </p>
      )}
      {result && !pending && <Outcome result={result} />}
      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(open) => {
          if (!open) selection.askPurge(null);
        }}
        title={t('documents.trash.manyTitle', { count: confirming?.length ?? 0 })}
        description={t('documents.trash.manyBody', { count: confirming?.length ?? 0 })}
        cancelLabel={t('documents.trash.keep')}
        confirmLabel={t('documents.trash.purge')}
        onConfirm={() => {
          if (!confirming) return;
          selection.askPurge(null);
          run('purge', confirming);
        }}
      />
    </div>
  );
}

function Outcome({
  result: { action, done, failed },
}: {
  readonly result: NonNullable<ReturnType<typeof useTrashSelection>['result']>;
}) {
  const { t } = useTranslation();
  const taken = failed.filter(({ error }) => error instanceof HttpError && error.status === 409);
  const parts = [
    t(action === 'restore' ? 'documents.trash.restoredMany' : 'documents.trash.purgedMany', {
      count: done.length,
    }),
    ...(failed.length > 0 ? [t('documents.trash.failedMany', { count: failed.length })] : []),
    ...taken.map(({ doc, error }) => trashError(error, doc, t)),
  ];
  return (
    <p
      role={failed.length > 0 ? 'alert' : 'status'}
      className={`text-sm ${failed.length > 0 ? 'text-danger' : 'text-text-muted'}`}
    >
      {parts.join(' ')}
    </p>
  );
}
