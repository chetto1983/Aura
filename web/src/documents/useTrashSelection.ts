import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { refreshDocuments } from './documentQueries';
import { showAgain } from './movedAway';
import { purgeDocument, restoreDocument, type TrashedDocument } from './trashApi';
import { HttpError } from '@/api/json';

export function useTrashRefresh(identity: string | undefined) {
  const client = useQueryClient();
  return () =>
    Promise.all([
      client.invalidateQueries({ queryKey: ['documents-trash', identity] }),
      refreshDocuments(client, identity),
    ]);
}

export function trashError(err: unknown, doc: TrashedDocument | undefined, t: TFunction) {
  if (err instanceof HttpError && err.status === 409)
    return t('documents.trash.taken', { name: doc?.file_name ?? '' });
  return t('documents.trash.failed');
}

interface Run {
  readonly action: 'restore' | 'purge';
  readonly targets: readonly TrashedDocument[];
}

async function runEach({ action, targets }: Run) {
  const write = action === 'restore' ? restoreDocument : purgeDocument;
  const done: string[] = [];
  const failed: { readonly doc: TrashedDocument; readonly error: unknown }[] = [];
  for (const doc of targets) {
    try {
      await write(doc.record_id);
      done.push(doc.record_id);
    } catch (error) {
      failed.push({ doc, error });
    }
  }
  return { action, done, failed };
}

/** The trash's selection and what is done to many documents at once, one request after another. */
export function useTrashSelection(
  documents: readonly TrashedDocument[],
  identity: string | undefined,
) {
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  // What the confirmation counted: a document that reaches the trash meanwhile is not in it.
  const [confirming, setConfirming] = useState<readonly TrashedDocument[] | null>(null);
  const refresh = useTrashRefresh(identity);
  const client = useQueryClient();
  const mutation = useMutation({
    mutationFn: runEach,
    onSuccess: async ({ action, done }, { targets }) => {
      if (action === 'restore') {
        const back = targets.filter((doc) => done.includes(doc.record_id));
        showAgain(
          client,
          identity ?? '',
          back.map((doc) => doc.original_key),
        );
      }
      setSelected((previous) => new Set([...previous].filter((id) => !done.includes(id))));
      await refresh();
    },
  });
  const chosen = documents.filter((doc) => selected.has(doc.record_id));

  return {
    chosen,
    confirming,
    pending: mutation.isPending,
    result: mutation.data,
    reset: mutation.reset,
    run: mutation.mutate,
    has: (id: string) => selected.has(id),
    toggle: (id: string) => {
      setSelected((previous) => {
        const next = new Set(previous);
        if (!next.delete(id)) next.add(id);
        return next;
      });
    },
    toggleAll: () => {
      setSelected(
        new Set(chosen.length === documents.length ? [] : documents.map((doc) => doc.record_id)),
      );
    },
    askPurge: setConfirming,
  };
}
