import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { RotateCcw, Trash2, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { PageHeading } from '../shell/PageHeading';
import { showAgain } from './movedAway';
import { fetchTrash, purgeDocument, restoreDocument, type TrashedDocument } from './trashApi';
import { TrashBulkBar } from './TrashBulkBar';
import type { TrashOutcome } from './trashPicked';
import { trashError, useTrashRefresh, useTrashSelection } from './useTrashSelection';
import { useCapabilities } from '@/admin/useAdmin';
import { cn } from '@/lib/utils';
import { Button } from '@/components/ui/button';
import { Checkbox } from '@/components/ui/checkbox';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { Label } from '@/components/ui/label';

/** How long the undo offer stays after a delete. */
const UNDO_WINDOW_MS = 10_000;

/** The trash (spec A4): what the operator deleted, newest first, each with its purge date, to
 * restore where it was or delete for good. */
export function DocumentTrash() {
  const { t, i18n } = useTranslation();
  const { identityId } = useCapabilities();
  const refresh = useTrashRefresh(identityId);
  const client = useQueryClient();
  const [purging, setPurging] = useState<TrashedDocument | null>(null);
  const trash = useQuery({
    queryKey: ['documents-trash', identityId],
    enabled: !!identityId,
    queryFn: ({ signal }) => fetchTrash(signal),
  });
  const selection = useTrashSelection(trash.data ?? [], identityId);
  const restore = useMutation({
    mutationFn: (doc: TrashedDocument) => restoreDocument(doc.record_id),
    onSuccess: (_answer, doc) => {
      showAgain(client, identityId, [doc.original_key]);
      return refresh();
    },
  });
  const purge = useMutation({
    mutationFn: (doc: TrashedDocument) => purgeDocument(doc.record_id),
    onSuccess: async () => {
      setPurging(null);
      await refresh();
    },
  });
  const day = (at: string) =>
    new Intl.DateTimeFormat(i18n.language, { dateStyle: 'medium' }).format(new Date(at));
  const failure = restore.error ?? purge.error;
  const busy = restore.isPending || purge.isPending || selection.pending;

  return (
    <div className="h-full overflow-y-auto p-4 md:p-6 [scrollbar-gutter:stable]">
      <PageHeading className="font-display text-2xl">{t('documents.trash.title')}</PageHeading>
      <p className="my-3 max-w-2xl text-sm text-text-muted">{t('documents.trash.hint')}</p>
      {failure && (
        <p role="alert" className="mb-3 text-sm text-danger">
          {trashError(failure, restore.error ? restore.variables : purge.variables, t)}
        </p>
      )}
      {trash.isError && (
        <p role="alert" className="text-sm">
          {t('documents.trash.loadFailed')}{' '}
          <Button
            variant="outline"
            onClick={() => {
              void trash.refetch();
            }}
          >
            {t('documents.workspace.retry')}
          </Button>
        </p>
      )}
      {trash.isPending && <p role="status">{t('documents.loading')}</p>}
      {trash.data?.length === 0 && (
        <p className="text-sm text-text-muted">{t('documents.trash.empty')}</p>
      )}
      <TrashBulkBar
        documents={trash.data ?? []}
        selection={selection}
        disabled={busy}
        onStart={() => {
          restore.reset();
          purge.reset();
        }}
      />
      <ul className="flex max-w-3xl flex-col gap-2" aria-label={t('documents.trash.title')}>
        {trash.data?.map((doc) => (
          <li
            key={doc.record_id}
            className="flex flex-wrap items-center gap-3 rounded-xl border border-border bg-surface-2 p-3"
          >
            <Label
              htmlFor={`trash-${doc.record_id}`}
              className="min-h-11 min-w-11 cursor-pointer justify-center"
            >
              <Checkbox
                id={`trash-${doc.record_id}`}
                checked={selection.has(doc.record_id)}
                disabled={busy}
                onCheckedChange={() => {
                  selection.toggle(doc.record_id);
                }}
                aria-label={t('documents.trash.select', { name: doc.file_name })}
              />
            </Label>
            <div className="min-w-0 flex-1 basis-56">
              <p className="break-words font-semibold">{doc.file_name}</p>
              <p className="text-xs text-text-muted">
                {t('documents.trash.purgeOn', {
                  trashed: day(doc.trashed_at),
                  purge: day(doc.purge_after),
                })}
              </p>
            </div>
            <Button
              variant="outline"
              disabled={busy}
              aria-label={`${t('documents.trash.restore')} ${doc.file_name}`}
              onClick={() => {
                selection.reset();
                purge.reset();
                restore.mutate(doc);
              }}
            >
              <RotateCcw aria-hidden className="size-4" />
              {t('documents.trash.restore')}
            </Button>
            <Button
              variant="ghost"
              disabled={busy}
              aria-label={`${t('documents.trash.purge')} ${doc.file_name}`}
              className="text-danger"
              onClick={() => {
                setPurging(doc);
              }}
            >
              <Trash2 aria-hidden className="size-4" />
              {t('documents.trash.purge')}
            </Button>
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={purging !== null}
        onOpenChange={(open) => {
          if (!open) setPurging(null);
        }}
        title={t('documents.trash.purgeTitle', { name: purging?.file_name ?? '' })}
        description={t('documents.trash.purgeBody')}
        cancelLabel={t('documents.trash.keep')}
        confirmLabel={t('documents.trash.purge')}
        confirmPending={purge.isPending}
        onConfirm={() => {
          if (!purging) return;
          selection.reset();
          restore.reset();
          purge.mutate(purging);
        }}
      />
    </div>
  );
}

/** The offer to undo a delete, for UNDO_WINDOW_MS after it. Undo restores the documents where
 * they were; the library lists them again once the ingest has indexed them. */
export function TrashUndoToast({
  outcome: { moved, failed, changed, stopped },
  onDone,
  high = false,
}: {
  readonly outcome: TrashOutcome;
  readonly onDone: () => void;
  /** At the top of a phone's screen, where the bottom holds the page's own buttons. */
  readonly high?: boolean;
}) {
  const { t } = useTranslation();
  const { identityId } = useCapabilities();
  const refresh = useTrashRefresh(identityId);
  const client = useQueryClient();
  // The time does not run while the person is on it.
  const [held, setHeld] = useState(false);
  // What an undo has still to bring back: a second press does not ask again for the others.
  const left = useRef(moved);
  const undo = useMutation({
    mutationFn: async () => {
      const stayed: TrashedDocument[] = [];
      let why = '';
      for (const doc of left.current) {
        try {
          await restoreDocument(doc.record_id);
          showAgain(client, identityId, [doc.original_key]);
        } catch (error) {
          stayed.push(doc);
          why ||= trashError(error, doc, t);
        }
      }
      left.current = stayed;
      if (!why) return;
      const back = moved.length - stayed.length;
      const said = back > 0 ? [t('documents.trash.restoredMany', { count: back }), why] : [why];
      throw new Error(said.join(' '));
    },
    onSettled: refresh,
  });
  useEffect(() => {
    if (undo.isPending || held) return;
    const timer = setTimeout(onDone, UNDO_WINDOW_MS);
    return () => {
      clearTimeout(timer);
    };
  }, [undo.isPending, held, onDone]);
  const one = moved.length === 1 ? moved[0]?.file_name : undefined;
  let message = [
    ...(one === undefined ? [] : [t('documents.trash.moved', { name: one })]),
    ...(moved.length > 1 ? [t('documents.trash.movedMany', { count: moved.length })] : []),
    ...(failed > 0 ? [t('documents.trash.notMoved', { count: failed })] : []),
    ...(changed ? [t('documents.trash.filterChanged')] : []),
    ...(stopped ? [t(`documents.trash.${moved.length > 0 ? 'stopped' : 'stoppedNone'}`)] : []),
  ].join(' ');
  if (undo.isSuccess)
    message =
      one === undefined
        ? t('documents.trash.restoredMany', { count: moved.length })
        : t('documents.trash.restored', { name: one });
  else if (undo.isError) message = undo.error.message;
  return (
    <div
      role="status"
      onFocus={() => {
        setHeld(true);
      }}
      onBlur={() => {
        setHeld(false);
      }}
      className={cn(
        'fixed bottom-4 left-1/2 z-50 flex w-[min(32rem,calc(100%-2rem))] -translate-x-1/2 items-center gap-3 rounded-xl border border-border bg-surface-2 px-4 py-3 text-sm shadow-lg',
        high && 'max-md:top-[calc(3.75rem+env(safe-area-inset-top))] max-md:bottom-auto',
      )}
    >
      <p className="min-w-0 flex-1 break-words">{message}</p>
      {moved.length > 0 && !undo.isSuccess && (
        <Button
          variant="outline"
          disabled={undo.isPending}
          onClick={() => {
            // The button goes with the focus on it, and no blur may follow: the time runs again.
            setHeld(false);
            undo.mutate();
          }}
        >
          <RotateCcw aria-hidden className="size-4" />
          {t('documents.trash.undo')}
        </Button>
      )}
      <Button
        variant="ghost"
        size="icon"
        aria-label={t('documents.trash.dismiss')}
        onClick={onDone}
      >
        <X aria-hidden />
      </Button>
    </div>
  );
}
