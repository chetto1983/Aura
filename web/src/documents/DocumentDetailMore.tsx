import { useRef, useState, type ReactNode } from 'react';
import { MoreHorizontal } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { downloadLinks } from '@/chat/artifacts/downloadAll';
import { SaveFilesBar } from '@/chat/artifacts/SaveFileLink';
import { useShareFiles } from '@/chat/artifacts/useSaveFile';
import { Dialog, DialogContent, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Drawer } from '@/shell/Drawer';

/** What "…" opens: on a phone also what a computer has under its tabs. */
export type MorePanel = 'content' | 'notes' | 'history' | 'similar';

interface DocumentDetailMoreProps {
  readonly phone: boolean;
  readonly busy: boolean;
  /** Absent once the file is gone. */
  readonly file: { readonly href: string; readonly fileName: string } | undefined;
  readonly className: string;
  readonly panel: (which: MorePanel) => ReactNode;
  /** Absent for a file no app edits here. */
  readonly onEdit?: (() => void) | undefined;
  /** Absent while nothing changed. */
  readonly onUndo?: (() => void) | undefined;
  readonly onTrash: () => void;
}

/** The "…" of an open document, and what its entries open. */
export function DocumentDetailMore(props: DocumentDetailMoreProps) {
  const { phone, busy, file, onEdit, onUndo } = props;
  const { t } = useTranslation();
  const [shown, setShown] = useState<MorePanel | null>(null);
  const button = useRef<HTMLButtonElement>(null);
  const share = useShareFiles();
  const links = file ? [{ ...file, mimeType: '' }] : [];
  const close = () => {
    setShown(null);
  };
  const entry = (label: string, onSelect: () => void, danger = false) => (
    <DropdownMenuItem
      key={label}
      disabled={busy}
      variant={danger ? 'destructive' : 'default'}
      className="min-h-[44px] px-3 md:min-h-9"
      onSelect={onSelect}
    >
      {label}
    </DropdownMenuItem>
  );
  const panels: readonly MorePanel[] = phone
    ? ['content', 'notes', 'history', 'similar']
    : ['similar'];
  const title = shown === null ? '' : t(`documents.detail.${shown}`);
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <button
            ref={button}
            type="button"
            aria-label={t('documents.detail.more')}
            className={props.className}
          >
            <MoreHorizontal aria-hidden="true" className="size-5" />
          </button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="w-56">
          {panels.map((which) =>
            entry(t(`documents.detail.${which}`), () => {
              setShown(which);
            }),
          )}
          {onEdit && entry(t('documents.detail.paper.edit'), onEdit)}
          {onUndo && entry(t('documents.detail.undo'), onUndo)}
          {phone && (
            <>
              {file &&
                entry(t('documents.detail.paper.download'), () => {
                  if (!share.save(links)) void downloadLinks(links);
                })}
              {entry(t('documents.trash.moveToTrash'), props.onTrash, true)}
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      {phone ? (
        <Drawer open={shown !== null} side="bottom" tall title={title} onClose={close}>
          <div className="p-4">{shown && props.panel(shown)}</div>
        </Drawer>
      ) : (
        <Dialog
          open={shown !== null}
          onOpenChange={(open) => {
            if (!open) close();
          }}
        >
          <DialogContent
            aria-describedby={undefined}
            // The dialog has no trigger of its own: the focus goes back to the button that led to it.
            onCloseAutoFocus={(event) => {
              event.preventDefault();
              button.current?.focus();
            }}
          >
            <DialogHeader>
              <DialogTitle>{title}</DialogTitle>
            </DialogHeader>
            <div className="max-h-[60vh] overflow-y-auto">{shown && props.panel(shown)}</div>
          </DialogContent>
        </Dialog>
      )}
      <SaveFilesBar
        held={share.held}
        onSave={() => {
          share.save(links);
        }}
      />
    </>
  );
}
