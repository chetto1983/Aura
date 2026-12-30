import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router';
import { useTranslation } from 'react-i18next';
import { Trash2 } from 'lucide-react';
import { PageHeading } from '../shell/PageHeading';
import { documentsQuery, errorMessage } from './documentsApi';
import { deleteView, saveView, type SavedView } from './workspaceApi';
import { savedViewHref, type DocumentQuery } from './documentRoute';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Checkbox } from '@/components/ui/checkbox';
import {
  Dialog,
  DialogContent,
  type DialogContentProps,
  DialogFooter,
  DialogTitle,
} from '@/components/ui/dialog';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

function useViewWrite(identity: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async (work: () => Promise<unknown>) => {
      await work();
    },
    onSuccess: () => client.invalidateQueries({ queryKey: ['documents-views', identity] }),
  });
}

/** Names the view on screen and keeps it. */
export function SaveViewDialog({
  identity,
  query,
  onClose,
  onCloseAutoFocus,
}: {
  readonly identity: string;
  readonly query: DocumentQuery;
  readonly onClose: () => void;
  readonly onCloseAutoFocus: NonNullable<DialogContentProps['onCloseAutoFocus']>;
}) {
  const { t } = useTranslation();
  const [name, setName] = useState('');
  const write = useViewWrite(identity);
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent
        aria-describedby={undefined}
        showCloseButton={false}
        onCloseAutoFocus={onCloseAutoFocus}
        className="w-[calc(100vw-2rem)] max-w-sm"
      >
        <DialogTitle>{t('documents.workspace.saveView')}</DialogTitle>
        <form
          className="space-y-3"
          onSubmit={(event) => {
            event.preventDefault();
            if (write.isPending || !name.trim()) return;
            write.mutate(
              () =>
                saveView({
                  name: name.trim(),
                  version: 1,
                  query: documentsQuery(query.filter, { ...query.page, offset: 0 }),
                  display: query.display,
                  pinned: false,
                  dashboard: false,
                }),
              { onSuccess: onClose },
            );
          }}
        >
          <label className="text-sm">
            {t('documents.workspace.viewName')}
            <Input
              aria-label={t('documents.workspace.viewName')}
              maxLength={80}
              required
              value={name}
              onChange={(event) => {
                setName(event.target.value);
              }}
            />
          </label>
          <DialogFooter>
            <Button type="button" variant="ghost" onClick={onClose}>
              {t('documents.workspace.cancel')}
            </Button>
            <Button type="submit" disabled={write.isPending || !name.trim()}>
              {t('documents.workspace.save')}
            </Button>
          </DialogFooter>
          {write.isError && (
            <p role="alert" className="text-sm text-danger">
              {errorMessage(write.error)}
            </p>
          )}
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function SavedViews({
  identity,
  views,
  error,
  onRetry,
}: {
  readonly identity: string;
  readonly views: readonly SavedView[];
  readonly error: boolean;
  readonly onRetry: () => void;
}) {
  const { t } = useTranslation();
  return (
    <section className="h-full overflow-y-auto p-4 md:p-6 [scrollbar-gutter:stable]">
      <PageHeading className="mb-5 font-display text-2xl font-semibold">
        {t('documents.workspace.views')}
      </PageHeading>
      {error ? (
        <p role="alert">
          {t('documents.loadFailed')}{' '}
          <Button onClick={onRetry}>{t('documents.workspace.retry')}</Button>
        </p>
      ) : views.length === 0 ? (
        <p className="text-sm text-text-muted">{t('documents.workspace.noViews')}</p>
      ) : (
        <ul className="max-w-3xl space-y-3">
          {views.map((view) => (
            <ViewEditor key={view.id} identity={identity} view={view} />
          ))}
        </ul>
      )}
    </section>
  );
}
function ViewEditor({ identity, view }: { readonly identity: string; readonly view: SavedView }) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState(view);
  const write = useViewWrite(identity);
  return (
    <li className="rounded-xl border border-border bg-surface p-4">
      <form
        className="flex flex-wrap items-center gap-3"
        onSubmit={(event) => {
          event.preventDefault();
          if (!write.isPending) write.mutate(() => saveView(draft, view.id));
        }}
      >
        <label className="min-w-0 flex-[1_1_16rem] text-sm">
          {t('documents.workspace.viewName')}
          <Input
            required
            maxLength={80}
            aria-label={t('documents.workspace.viewName')}
            value={draft.name}
            onChange={(event) => {
              setDraft({ ...draft, name: event.target.value });
            }}
          />
        </label>
        <Link to={savedViewHref(view)} className="text-sm text-info underline">
          {t('documents.workspace.openView')}
        </Link>
        <label className="flex min-h-[44px] items-center gap-2 text-sm">
          <Checkbox
            checked={draft.pinned}
            onCheckedChange={(value) => {
              setDraft({ ...draft, pinned: value === true });
            }}
          />
          {t('documents.workspace.pin')}
        </label>
        <label className="flex min-h-[44px] items-center gap-2 text-sm">
          <Checkbox
            checked={draft.dashboard}
            onCheckedChange={(value) => {
              setDraft({ ...draft, dashboard: value === true });
            }}
          />
          {t('documents.workspace.dashboard')}
        </label>
        <Button type="submit" disabled={write.isPending || !draft.name.trim()}>
          {t('documents.workspace.save')}
        </Button>
        <DeleteSavedViewButton identity={identity} view={view} disabled={write.isPending} />
      </form>
      {write.isError && (
        <p role="alert" className="text-sm text-danger">
          {errorMessage(write.error)}
        </p>
      )}
      {write.isSuccess && (
        <p role="status" className="text-xs text-text-muted">
          {t('documents.workspace.viewSaved')}
        </p>
      )}
    </li>
  );
}

export function DeleteSavedViewButton({
  identity,
  view,
  iconOnly = false,
  disabled = false,
}: {
  readonly identity: string;
  readonly view: SavedView;
  readonly iconOnly?: boolean;
  readonly disabled?: boolean;
}) {
  const { t } = useTranslation();
  const [confirm, setConfirm] = useState(false);
  const write = useViewWrite(identity);
  const label = `${t('documents.workspace.delete')}: ${view.name}`;
  return (
    <ConfirmDialog
      trigger={
        <Button
          type="button"
          variant="ghost"
          size={iconOnly ? 'icon' : 'default'}
          aria-label={iconOnly ? label : undefined}
          title={iconOnly ? label : undefined}
          disabled={disabled || write.isPending}
          onClick={() => {
            write.reset();
          }}
        >
          {iconOnly ? <Trash2 aria-hidden="true" /> : t('documents.workspace.delete')}
        </Button>
      }
      open={confirm}
      onOpenChange={setConfirm}
      title={t('documents.workspace.deleteTitle')}
      description={view.name}
      cancelLabel={t('documents.workspace.cancel')}
      confirmLabel={t(write.isError ? 'documents.workspace.retry' : 'documents.bulk.confirm')}
      confirmPending={write.isPending}
      onConfirm={() => {
        if (write.isPending) return;
        write.mutate(() => deleteView(view.id), {
          onSuccess: () => {
            setConfirm(false);
          },
        });
      }}
    >
      {write.isError && (
        <p role="alert" className="text-sm text-danger">
          {errorMessage(write.error)}
        </p>
      )}
    </ConfirmDialog>
  );
}
