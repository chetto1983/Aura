import { useRef, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { MoreHorizontal } from 'lucide-react';
import { documentsQuery, errorMessage } from './documentsApi';
import { deleteView, saveView, type SavedView } from './workspaceApi';
import type { DocumentQuery } from './documentRoute';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import {
  Dialog,
  DialogContent,
  type DialogContentProps,
  DialogFooter,
  DialogTitle,
} from '@/components/ui/dialog';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';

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
  return (
    <ViewNameDialog
      identity={identity}
      title={t('documents.workspace.saveView')}
      initial=""
      save={(name) =>
        saveView({
          name,
          version: 1,
          query: documentsQuery(query.filter, { ...query.page, offset: 0 }),
          display: query.display,
          pinned: false,
          dashboard: false,
        })
      }
      onClose={onClose}
      onCloseAutoFocus={onCloseAutoFocus}
    />
  );
}

/** Asks a view's name, and writes it with save. */
function ViewNameDialog({
  identity,
  title,
  initial,
  save,
  onClose,
  onCloseAutoFocus,
}: {
  readonly identity: string;
  readonly title: string;
  readonly initial: string;
  readonly save: (name: string) => Promise<unknown>;
  readonly onClose: () => void;
  readonly onCloseAutoFocus: NonNullable<DialogContentProps['onCloseAutoFocus']>;
}) {
  const { t } = useTranslation();
  const [name, setName] = useState(initial);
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
        <DialogTitle>{title}</DialogTitle>
        <form
          className="space-y-3"
          onSubmit={(event) => {
            event.preventDefault();
            if (write.isPending || !name.trim()) return;
            write.mutate(() => save(name.trim()), { onSuccess: onClose });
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

/** A saved view's own menu in the column: rename it, or delete it. */
export function SavedViewActions({
  identity,
  view,
}: {
  readonly identity: string;
  readonly view: SavedView;
}) {
  const { t } = useTranslation();
  const [dialog, setDialog] = useState<'rename' | 'delete' | null>(null);
  const close = () => {
    setDialog(null);
  };
  // The dialogs have no trigger of their own: the focus goes back to the button that led to them.
  const trigger = useRef<HTMLButtonElement>(null);
  // Where it goes once that button has gone with its view.
  const after = useRef<HTMLElement | null>(null);
  const refocus = (event: Event) => {
    event.preventDefault();
    (trigger.current?.isConnected ? trigger.current : after.current)?.focus();
  };
  const findAfter = () => {
    const row = trigger.current?.closest('[data-view-row]');
    const beside = [row?.nextElementSibling, row?.previousElementSibling].find((other) =>
      other?.matches('[data-view-row]'),
    );
    after.current =
      beside?.querySelector('a') ??
      trigger.current?.closest('nav')?.querySelector('a[href="/documents/inbox"]') ??
      null;
  };
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button
            ref={trigger}
            variant="ghost"
            size="icon"
            className="min-h-[44px] min-w-[44px] shrink-0"
            aria-label={`${t('documents.workspace.more')}: ${view.name}`}
          >
            <MoreHorizontal aria-hidden="true" />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem
            className="min-h-[44px] md:min-h-8"
            onSelect={() => {
              setDialog('rename');
            }}
          >
            {t('documents.workspace.rename')}
          </DropdownMenuItem>
          <DropdownMenuItem
            className="min-h-[44px] md:min-h-8"
            onSelect={() => {
              setDialog('delete');
            }}
          >
            {t('documents.workspace.delete')}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      {dialog === 'rename' && (
        <ViewNameDialog
          identity={identity}
          title={t('documents.workspace.rename')}
          initial={view.name}
          save={(name) => saveView({ ...view, name }, view.id)}
          onClose={close}
          onCloseAutoFocus={refocus}
        />
      )}
      {dialog === 'delete' && (
        <DeleteViewDialog
          identity={identity}
          view={view}
          onDelete={findAfter}
          onClose={close}
          onCloseAutoFocus={refocus}
        />
      )}
    </>
  );
}

function DeleteViewDialog({
  identity,
  view,
  onDelete,
  onClose,
  onCloseAutoFocus,
}: {
  readonly identity: string;
  readonly view: SavedView;
  /** Before the delete is asked, while the view's row still stands. */
  readonly onDelete: () => void;
  readonly onClose: () => void;
  readonly onCloseAutoFocus: NonNullable<DialogContentProps['onCloseAutoFocus']>;
}) {
  const { t } = useTranslation();
  const write = useViewWrite(identity);
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      onCloseAutoFocus={onCloseAutoFocus}
      title={t('documents.workspace.deleteTitle')}
      description={view.name}
      cancelLabel={t('documents.workspace.cancel')}
      confirmLabel={t(write.isError ? 'documents.workspace.retry' : 'documents.bulk.confirm')}
      confirmPending={write.isPending}
      onConfirm={() => {
        if (write.isPending) return;
        onDelete();
        write.mutate(() => deleteView(view.id), { onSuccess: onClose });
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
