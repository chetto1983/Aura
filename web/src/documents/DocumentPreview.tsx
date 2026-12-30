import { lazy, Suspense, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Pencil } from 'lucide-react';
import type { DocumentRow } from './documentsApi';
import { pictureURL } from './documentsModel';
import { PaperPicture } from './PaperPicture';
import { PdfPaper } from './PdfPaper';
import { previewKind } from '@/chat/artifacts/artifactMeta';
import { AssetSourceContext } from '@/chat/artifacts/renderers/assetSourceContext';
import { PreviewLoading } from '@/chat/artifacts/renderers/PreviewStatus';
import {
  previewActionClass,
  PreviewActionsContext,
} from '@/chat/artifacts/renderers/previewActionsContext';
import { PreviewByKind } from '@/chat/artifacts/renderers/previewDispatch';
import { directURL, FILE_MANAGER_SOURCE } from '@/files/filesApi';
import { usePhoneShell } from '@/shell/breakpoints';

const CraftFrame = lazy(() => import('@/chat/artifacts/renderers/CraftFrame'));

/** The kinds a Craft app opens, which a phone does not start. */
const OFFICE = ['docx', 'xlsx', 'pptx'];

export function DocumentPreview({ doc }: { readonly doc: DocumentRow }) {
  const { t } = useTranslation();
  const [actions, setActions] = useState<HTMLElement | null>(null);
  const [editing, setEditing] = useState(false);
  const phone = usePhoneShell();
  // Decided once: a window made narrow must not close an app that holds an unsaved edit.
  const [openedOnPhone] = useState(phone);
  const id = `/${doc.source_key}`;
  const kind = previewKind('', doc.file_name, doc.file_type);
  const asset = { assetId: id, mimeType: '', fileName: doc.file_name };
  const paper = {
    picture: pictureURL(doc),
    download: directURL(id, true),
    fileName: doc.file_name,
  };
  const shown = () => {
    if (kind === 'pdf' && editing) return <CraftFrame app="pdfcraft" {...asset} />;
    if (kind === 'pdf')
      return <PdfPaper key={doc.raw_sha256} url={directURL(id, false)} {...paper} />;
    if (openedOnPhone && OFFICE.includes(kind)) return <PaperPicture {...paper} />;
    return (
      <PreviewByKind
        kind={kind}
        asset={asset}
        downloadFallback={
          <a
            href={directURL(id, true)}
            className="grid h-full place-items-center text-sm text-info underline"
          >
            {t('artifacts.preview.downloadFallback')}
          </a>
        }
      />
    );
  };
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex min-h-12 flex-wrap items-center justify-between gap-3 border-b border-border px-4 py-2">
        <h2 className="text-xs font-semibold tracking-wider text-text-muted uppercase">
          {t('documents.detail.preview')}
        </h2>
        <div className="flex items-center gap-3">
          <span ref={setActions} className="flex items-center gap-3" />
          {kind === 'pdf' && !editing && !phone && (
            <button
              type="button"
              className={previewActionClass}
              onClick={() => {
                setEditing(true);
              }}
            >
              <Pencil aria-hidden="true" className="size-4" />
              {t('documents.detail.paper.edit')}
            </button>
          )}
          <a
            className="inline-flex min-h-[44px] items-center text-sm text-info underline"
            href={directURL(id, true)}
          >
            {t('artifacts.preview.downloadOriginal')}
          </a>
        </div>
      </div>
      <div className="min-h-0 flex-1">
        <AssetSourceContext.Provider value={FILE_MANAGER_SOURCE}>
          <PreviewActionsContext.Provider value={actions}>
            <Suspense fallback={<PreviewLoading />}>{shown()}</Suspense>
          </PreviewActionsContext.Provider>
        </AssetSourceContext.Provider>
      </div>
    </div>
  );
}
