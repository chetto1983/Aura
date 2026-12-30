import { useRef } from 'react';
import { Link } from 'react-router';
import { useTranslation } from 'react-i18next';
import { Upload } from 'lucide-react';
import type { useDocumentUploads } from './useDocumentUploads';
import { documentHref, readDocumentQuery } from './documentRoute';
import { UploadDuplicates } from './DocumentDuplicates';
import { Button } from '@/components/ui/button';
import { ariaKeys, useShortcuts } from '@/lib/shortcuts';

export function DocumentUpload({
  onFiles,
  short = false,
}: {
  readonly onFiles: (files: readonly File[]) => void;
  /** Beside the search, where one word says it. */
  readonly short?: boolean;
}) {
  const { t } = useTranslation();
  const label = t(`documents.workspace.${short ? 'uploadShort' : 'upload'}`);
  const input = useRef<HTMLInputElement>(null);
  useShortcuts('documents.list', { upload: () => input.current?.click() });
  return (
    <>
      <Button
        onClick={() => input.current?.click()}
        className="gap-2"
        aria-keyshortcuts={ariaKeys('documents.list', 'upload')}
      >
        <Upload aria-hidden="true" className="size-4" />
        {label}
      </Button>
      <input
        ref={input}
        type="file"
        multiple
        hidden
        aria-hidden="true"
        tabIndex={-1}
        aria-label={label}
        onChange={(event) => {
          onFiles(Array.from(event.target.files ?? []));
          event.target.value = '';
        }}
      />
    </>
  );
}
export function UploadQueue({ queue }: { readonly queue: ReturnType<typeof useDocumentUploads> }) {
  const { t } = useTranslation();
  return (
    <div className="mt-4">
      {queue.lookupFailed && (
        <p role="alert" className="mb-3 text-sm text-warning">
          {t('documents.workspace.lookupFailed')}
        </p>
      )}
      {queue.items.length === 0 && (
        <p className="text-sm text-text-muted">{t('documents.workspace.noUploads')}</p>
      )}
      <ul className="space-y-2">
        {queue.items.map((item) => (
          <li
            key={item.key}
            className="flex flex-wrap items-center gap-3 rounded-xl border border-border bg-surface p-3"
          >
            <div className="min-w-0 flex-[1_1_14rem]">
              <p className="break-words text-sm font-semibold">{item.name}</p>
              <p role="status" className="text-xs text-text-muted">
                {t(`documents.workspace.${item.status}`)}
              </p>
              {item.error && (
                <p role="alert" className="text-sm text-danger">
                  {item.error}
                </p>
              )}
            </div>
            {item.documentId ? (
              <Link
                className="text-sm text-info underline"
                to={documentHref(
                  item.documentId,
                  '/documents/library',
                  readDocumentQuery('file_type=all'),
                )}
              >
                {t('documents.workspace.open')}
              </Link>
            ) : item.sourceKey ? (
              <Link className="text-sm text-info underline" to="/documents/files">
                {t('documents.workspace.files')}
              </Link>
            ) : null}
            {item.status === 'failed' && item.file && (
              <Button
                variant="outline"
                onClick={() => {
                  queue.retry(item.key);
                }}
              >
                {t('documents.workspace.retry')}
              </Button>
            )}
            {item.status === 'needs_file' && (
              <label className="text-sm text-info">
                {t('documents.workspace.choose')}
                <input
                  type="file"
                  className="block max-w-52 text-xs"
                  onChange={(event) => {
                    const file = event.target.files?.[0];
                    if (file) queue.retry(item.key, file);
                  }}
                />
              </label>
            )}
            {item.status !== 'queued' && item.status !== 'uploading' && (
              <Button
                variant="ghost"
                onClick={() => {
                  queue.dismiss(item.key);
                }}
              >
                {t('documents.workspace.dismiss')}
              </Button>
            )}
            {item.documentId && <UploadDuplicates documentId={item.documentId} />}
          </li>
        ))}
      </ul>
    </div>
  );
}
