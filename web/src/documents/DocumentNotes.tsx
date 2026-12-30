import { useId, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { addNote, deleteNote, fetchNotes, type DocumentNote } from './documentsApi';
import { useCapabilities } from '@/admin/useAdmin';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { Textarea } from '@/components/ui/textarea';

/** The "Note" tab (spec A3): the operator's remarks on a document, newest first, written and
 * removed at once, each change in the history. A note is text: React renders it as written. */
export function DocumentNotes({
  id,
  draft,
  onDraft,
}: {
  readonly id: string;
  /** Held by the page: a tab or a sheet closed on it loses nothing. */
  readonly draft: string;
  readonly onDraft: (draft: string) => void;
}) {
  const { t, i18n } = useTranslation();
  const { identityId } = useCapabilities();
  const client = useQueryClient();
  const inputId = useId();
  const [removing, setRemoving] = useState<DocumentNote | null>(null);
  const key = ['document-notes', identityId, id];
  const notes = useQuery({
    queryKey: key,
    enabled: !!identityId,
    queryFn: ({ signal }) => fetchNotes(id, signal),
  });
  const refresh = () =>
    Promise.all([
      client.invalidateQueries({ queryKey: key }),
      client.invalidateQueries({ queryKey: ['document', identityId, id] }),
    ]);
  const add = useMutation({
    mutationFn: (text: string) => addNote(id, text),
    onSuccess: async () => {
      onDraft('');
      await refresh();
    },
  });
  const remove = useMutation({
    mutationFn: (noteId: string) => deleteNote(id, noteId),
    onSuccess: async () => {
      setRemoving(null);
      await refresh();
    },
  });
  const when = (at: string) =>
    new Intl.DateTimeFormat(i18n.language, { dateStyle: 'short', timeStyle: 'short' }).format(
      new Date(at),
    );

  return (
    <section aria-labelledby={`${inputId}-heading`} className="flex flex-col gap-3 text-sm">
      <h3 id={`${inputId}-heading`} className="sr-only">
        {t('documents.detail.notes')}
      </h3>
      <form
        className="flex flex-col gap-2"
        onSubmit={(event) => {
          event.preventDefault();
          if (draft.trim() !== '') add.mutate(draft);
        }}
      >
        <label htmlFor={inputId} className="text-xs font-semibold text-text-muted">
          {t('documents.detail.noteNew')}
        </label>
        <Textarea
          id={inputId}
          value={draft}
          rows={3}
          placeholder={t('documents.detail.notePlaceholder')}
          maxLength={10_000}
          onChange={(event) => {
            onDraft(event.target.value);
          }}
        />
        <Button type="submit" className="self-end" disabled={draft.trim() === '' || add.isPending}>
          {t('documents.detail.noteAdd')}
        </Button>
      </form>
      {(notes.isError || add.isError || remove.isError) && (
        <p role="alert" className="text-danger">
          {t('documents.detail.notesFailed')}
        </p>
      )}
      {notes.data?.length === 0 && (
        <p className="text-text-muted">{t('documents.detail.notesNone')}</p>
      )}
      <ul className="flex flex-col gap-2">
        {notes.data?.map((note) => (
          <li key={note.id} className="rounded-xl border border-border bg-surface-2 p-3">
            <div className="flex items-center gap-2 text-xs text-text-muted">
              <span className="font-semibold text-text">{t('documents.detail.noteByYou')}</span>
              <span>·</span>
              <time dateTime={note.at}>{when(note.at)}</time>
              <button
                type="button"
                className="ml-auto grid h-[44px] w-[44px] place-items-center md:size-8 rounded-full hover:bg-danger/15 hover:text-danger focus-visible:outline-2 focus-visible:outline-ring"
                aria-label={t('documents.detail.noteDelete')}
                onClick={() => {
                  setRemoving(note);
                }}
              >
                <Trash2 aria-hidden="true" className="size-4" />
              </button>
            </div>
            <p className="mt-1 break-words whitespace-pre-wrap text-[13px] text-text">
              {note.text}
            </p>
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) setRemoving(null);
        }}
        title={t('documents.detail.noteDeleteTitle')}
        description={t('documents.detail.noteDeleteBody')}
        cancelLabel={t('documents.detail.noteKeep')}
        confirmLabel={t('documents.detail.noteDelete')}
        confirmPending={remove.isPending}
        onConfirm={() => {
          if (removing !== null) remove.mutate(removing.id);
        }}
      />
    </section>
  );
}
