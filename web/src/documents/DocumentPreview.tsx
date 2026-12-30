import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ChevronLeft } from 'lucide-react';
import type { DocumentRow } from './documentsApi';
import { pictureURL, titleOf } from './documentsModel';
import { NoPaper, PaperPicture } from './PaperPicture';
import { editorOf, paperKind } from './paperKind';
import { PdfPaper } from './PdfPaper';
import { AssetSourceContext } from '@/chat/artifacts/renderers/assetSourceContext';
import { MediaStage } from '@/chat/artifacts/renderers/MediaStage';
import { PreviewLoading } from '@/chat/artifacts/renderers/PreviewStatus';
import { PreviewActionsContext } from '@/chat/artifacts/renderers/previewActionsContext';
import { PreviewByKind } from '@/chat/artifacts/renderers/previewDispatch';
import { directURL, FILE_MANAGER_SOURCE } from '@/files/filesApi';
import { cn } from '@/lib/utils';
import { useCloseRequest } from '@/shell/useCloseRequest';

const CraftFrame = lazy(() => import('@/chat/artifacts/renderers/CraftFrame'));
const ImagePreview = lazy(() => import('@/chat/artifacts/renderers/ImagePreview'));
const VideoPreview = lazy(() => import('@/chat/artifacts/renderers/VideoPreview'));

/** The kinds a Craft app opens, which a phone does not start. */
const OFFICE = ['docx', 'xlsx', 'pptx'];

/** What a tap opens on the whole screen; a player keeps its own taps. */
const TAPPABLE = ['pdf', 'image', 'text', 'html', 'download', ...OFFICE];

/** The paper itself, by the kind of its file, or the app that edits it. */
function Paper({
  doc,
  phone,
  editing,
  full,
  onGone,
}: {
  readonly doc: DocumentRow;
  readonly phone: boolean;
  readonly editing: boolean;
  readonly full: boolean;
  readonly onGone: () => void;
}) {
  const { t } = useTranslation();
  // Decided once: a window made narrow must not close an app that holds an unsaved edit.
  const [openedOnPhone] = useState(phone);
  const id = `/${doc.source_key}`;
  const kind = paperKind(doc);
  const asset = { assetId: id, mimeType: '', fileName: doc.file_name };
  const file = { download: directURL(id, true), fileName: doc.file_name };
  const editor = editorOf(doc);
  if (doc.unreadable)
    return <NoPaper text={t(`documents.workspace.unreadable.${doc.unreadable}`)} {...file} />;
  if (editing && editor) return <CraftFrame app={editor} {...asset} />;
  if (kind === 'pdf')
    return (
      <PdfPaper
        key={`${doc.source_key}:${doc.raw_sha256 ?? ''}`}
        url={directURL(id, false)}
        picture={pictureURL(doc)}
        full={full}
        onGone={onGone}
        {...file}
      />
    );
  // Not through PreviewByKind, which offers their editor beside them: here "…" does.
  if (kind === 'image')
    return (
      // A tall photograph starts at its top on a phone, as a page does.
      <div className="h-full overflow-auto pointer-coarse:[scrollbar-width:none] max-md:[&>[data-slot=media-stage]]:h-auto max-md:[&>[data-slot=media-stage]]:min-h-full max-md:[&>[data-slot=media-stage]]:pt-0">
        <ImagePreview key={doc.raw_sha256} {...asset} />
      </div>
    );
  if (kind === 'video')
    return (
      <MediaStage>
        <VideoPreview {...asset} className="w-fit max-w-full" />
      </MediaStage>
    );
  const picture = { picture: pictureURL(doc), ...file };
  if (openedOnPhone && OFFICE.includes(kind)) return <PaperPicture {...picture} />;
  const itself = (
    <PreviewByKind kind={kind} asset={asset} downloadFallback={<PaperPicture {...picture} />} />
  );
  // Its first page at a glance; the whole screen has the text to read.
  if (phone && kind === 'text' && !full) return <PaperPicture {...picture} otherwise={itself} />;
  return itself;
}

/**
 * The paper's side of an open document. On a computer its tools stand over the paper; on a phone a
 * tap opens it on the whole screen, where it stays when the phone is turned, and the phone's Back
 * closes that before the document.
 */
export function DocumentPreview({
  doc,
  phone,
  editing,
  tools,
  full,
  onFull,
  onGone,
}: {
  readonly doc: DocumentRow;
  readonly phone: boolean;
  readonly editing: boolean;
  readonly tools: ReactNode;
  readonly full: boolean;
  readonly onFull: (full: boolean) => void;
  /** The store has no file for this document. */
  readonly onGone: () => void;
}) {
  const { t } = useTranslation();
  const [actions, setActions] = useState<HTMLElement | null>(null);
  const close = () => {
    onFull(false);
  };
  useCloseRequest(full, close);
  const opener = useRef<HTMLButtonElement>(null);
  const closer = useRef<HTMLButtonElement>(null);
  const wasFull = useRef(false);
  const page = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (wasFull.current === full) return;
    wasFull.current = full;
    // A phone turned while the paper was whole has no button to go back to: the paper takes the focus.
    ((full ? closer : opener).current ?? page.current)?.focus();
  }, [full]);
  const title = titleOf(doc.file_name);
  return (
    <div
      ref={page}
      tabIndex={-1}
      {...(full
        ? {
            role: 'dialog',
            'aria-modal': true,
            'aria-label': title,
            onKeyDown: (event: { key: string; preventDefault: () => void }) => {
              if (event.key !== 'Escape') return;
              event.preventDefault();
              close();
            },
          }
        : {})}
      className={
        full
          ? 'fixed inset-0 z-50 flex flex-col bg-surface-3 pb-[env(safe-area-inset-bottom)]'
          : 'flex h-full min-h-0 flex-col bg-surface-3 outline-none'
      }
    >
      {full && (
        <div className="flex shrink-0 items-center gap-1 border-b border-border bg-surface px-1 pt-[env(safe-area-inset-top)]">
          <button
            ref={closer}
            type="button"
            aria-label={t('documents.detail.paper.close')}
            onClick={close}
            className="grid size-12 shrink-0 place-items-center rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <ChevronLeft aria-hidden="true" className="size-6" />
          </button>
          <p className="truncate pr-4 text-[0.95rem] font-semibold">{title}</p>
        </div>
      )}
      {!phone && !full && (
        <div className="flex shrink-0 flex-wrap items-center justify-end gap-2 px-6 pt-4 pb-3">
          <span ref={setActions} className="flex items-center gap-2 empty:hidden" />
          {tools}
        </div>
      )}
      <div className={cn('relative min-h-0 flex-1', (phone || full) && 'mt-3')}>
        <AssetSourceContext.Provider value={FILE_MANAGER_SOURCE}>
          <PreviewActionsContext.Provider value={actions}>
            <Suspense fallback={<PreviewLoading />}>
              <Paper doc={doc} phone={phone} editing={editing} full={full} onGone={onGone} />
            </Suspense>
          </PreviewActionsContext.Provider>
        </AssetSourceContext.Provider>
        {phone && !full && !editing && !doc.unreadable && TAPPABLE.includes(paperKind(doc)) && (
          <button
            ref={opener}
            type="button"
            aria-label={t('documents.detail.paper.open')}
            onClick={() => {
              onFull(true);
            }}
            // Under a sentence that takes the paper's place, which has a link of its own.
            className="absolute inset-0 z-[1] outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset"
          />
        )}
      </div>
    </div>
  );
}
